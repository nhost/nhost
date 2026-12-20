{
  pkgs,
  nixops-lib,
  nix2containerPkgs,
  vips,
}:
let
  name = "nhost-engine";
  version = "0.0.0-dev";
  created = "1970-01-01T00:00:00Z";
  submodule = "services/engine";

  fs = pkgs.lib.fileset;
  goSources = fs.fileFilter (f: f.hasExt "go");
  src = fs.toSource {
    root = ../..;
    fileset = fs.unions [
      ../../go.mod
      ../../go.sum
      ../../vendor
      ../../.golangci.yaml
      ../../govulncheck.yaml
      (goSources ../../internal/lib)
      (goSources ./.)
      (goSources ../auth/go)
      (goSources ../constellation)
      (goSources ../storage)
      # Inputs embedded by Auth and Storage. The service checks own their test fixtures.
      ../auth/email-templates
      ../auth/go/migrations/postgres
      ../storage/migrations/postgres
      ../storage/controller/openapi.yaml
    ];
  };

  # Shipped at share/email-templates like the standalone Auth image, so Auth
  # finds it from / after any AUTH_EMAIL_TEMPLATES_PATH mount.
  authEmailTemplates = fs.toSource {
    root = ../auth;
    fileset = ../auth/email-templates;
  };

  buildInputs = [ vips ];
  nativeBuildInputs = with pkgs; [
    clang
    pkg-config
  ];
  ldflags = [
    "-X main.Version=${version}"
    "-X github.com/nhost/nhost/services/storage/controller.buildVersion=${version}"
  ];

  package =
    (nixops-lib.go.package {
      inherit
        name
        version
        src
        submodule
        ldflags
        buildInputs
        nativeBuildInputs
        ;
      description = "Nhost Engine";
      postInstall = ''
        mv "$out/bin/engine" "$out/bin/${name}"
      '';
    }).overrideAttrs
      (old: {
        env = (old.env or { }) // {
          GOEXPERIMENT = "jsonv2";
        };
      });

  tmpFolder = pkgs.runCommand "engine-tmp" { } ''
    mkdir -p "$out/tmp"
  '';

  image = nix2containerPkgs.nix2container.buildImage {
    inherit name created;
    tag = version;
    maxLayers = 100;
    copyToRoot = [
      (pkgs.buildEnv {
        name = "engine-root";
        paths = [
          package
          pkgs.wget
          pkgs.cacert
        ];
        pathsToLink = [
          "/bin"
          "/etc/ssl"
        ];
      })
      (pkgs.runCommand "engine-vips" { } ''
        mkdir -p "$out/bin"
        ln -s ${vips.bin}/bin/{vips,vipsheader} "$out/bin/"
      '')
      (pkgs.runCommand "engine-auth-email-templates" { } ''
        mkdir -p "$out/share"
        cp -r ${authEmailTemplates}/email-templates "$out/share/email-templates"
      '')
      (pkgs.runCommand "engine-user" { } ''
        mkdir -p "$out/etc"
        echo 'engine:x:65532:65532:Engine:/tmp:/sbin/nologin' > "$out/etc/passwd"
        echo 'engine:x:65532:' > "$out/etc/group"
      '')
      tmpFolder
    ];

    # Multipart uploads can spill to disk even when the CLI overrides the UID.
    perms = [
      {
        path = tmpFolder;
        regex = "/tmp";
        mode = "1777";
      }
    ];

    config = {
      User = "65532:65532";
      Entrypoint = [ "/bin/${name}" ];
      Cmd = [ "serve" ];
      ExposedPorts."8000/tcp" = { };
      Env = [
        "PATH=/bin"
        "HOME=/tmp"
        "TMPDIR=/tmp"
        "MALLOC_ARENA_MAX=2"
        "SSL_CERT_FILE=${pkgs.cacert}/etc/ssl/certs/ca-bundle.crt"
      ];
    };
  };
in
{
  inherit package;

  dockerImage = pkgs.runCommand "image-as-dir" { } ''
    ${image.copyTo}/bin/copy-to dir:$out
  '';

  # The standalone services own generation, but the engine reaches additional symbols.
  check =
    pkgs.runCommand "check-engine"
      {
        __noChroot = true;
        nativeBuildInputs =
          (with pkgs; [
            nhost.go
            nhost.golines
            gofumpt
            nhost.golangci-lint
            nhost.govulncheck
            nhost.govulncheck-wrapper
          ])
          ++ buildInputs
          ++ nativeBuildInputs;
        CGO_ENABLED = "1";
        GOEXPERIMENT = "jsonv2";
      }
      ''
        set -o pipefail
        export HOME="$TMPDIR"
        cd ${src}

        ${package}/bin/${name} --version | grep -Fx '${name} version ${version}'
        golines -l --base-formatter=gofumpt ${submodule} internal/lib/clienv | diff - /dev/null
        echo "➜ Running govulncheck on ./${submodule}/..."
        govulncheck-wrapper -config ${src}/govulncheck.yaml -- -scan=symbol ./${submodule}/...
        go vet -tags integration ./${submodule}/test/...
        golangci-lint run --build-tags integration --timeout 600s ./${submodule}/... ./internal/lib/clienv/...
        go test -race -v ./${submodule}/... ./internal/lib/clienv/...

        mkdir "$out"
      '';

  devShell = nixops-lib.go.devShell {
    buildInputs = buildInputs ++ nativeBuildInputs;
    shellHook = "export CGO_ENABLED=1 GOEXPERIMENT=jsonv2";
  };
}

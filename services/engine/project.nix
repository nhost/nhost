{
  pkgs,
  nixops-lib,
  vips,
}:
let
  name = "nhost-engine";
  version = "0.0.0-dev";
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
in
{
  inherit package;

  # The standalone services own their generation and vulnerability checks.
  check =
    pkgs.runCommand "check-engine"
      {
        nativeBuildInputs =
          (with pkgs; [
            nhost.go
            nhost.golines
            gofumpt
            nhost.golangci-lint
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
        golangci-lint run --timeout 600s ./${submodule}/... ./internal/lib/clienv/...
        go test -race -v ./${submodule}/... ./internal/lib/clienv/...

        mkdir "$out"
      '';

  devShell = nixops-lib.go.devShell {
    buildInputs = buildInputs ++ nativeBuildInputs;
    shellHook = "export CGO_ENABLED=1 GOEXPERIMENT=jsonv2";
  };

  # Provide the Docker CLI (including Compose and Buildx), Node.js and pnpm.
  # Use the runner's Docker daemon.
  composeDevShell = pkgs.mkShellNoCC {
    packages = with pkgs; [
      docker-client
      nhost.nodejs
      nhost.pnpm
    ];
  };
}

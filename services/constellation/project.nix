{
  self,
  pkgs,
  nixops-lib,
}:
let
  name = "constellation";
  description = "Nhost GraphQL Engine";
  version = "0.0.0-dev";
  created = "1970-01-01T00:00:00Z";
  submodule = "services/${name}";

  fs = pkgs.lib.fileset;

  src = fs.toSource {
    root = ../..;
    fileset = fs.unions [
      ../../go.mod
      ../../go.sum
      ../../vendor
      ../../.golangci.yaml
      ../../govulncheck.yaml
      ../../internal/lib/oapi
      ../../internal/lib/serve
      ../../internal/lib/clienv
      ../../internal/lib/clidocs
      ../../internal/lib/syncmap
      (fs.fileFilter (f: f.hasExt "go") ./.)
      # oapi-codegen inputs consumed by `go generate` in the hermetic build.
      ./api/openapi.yaml
      ./api/spec.cfg.yaml
      ./api/server.cfg.yaml
      ./api/types.cfg.yaml
      ./connector/testdata
      ./connector/sql/postgres/testdata
      ./connector/sql/sqlite/testdata
      ./connector/sql/graphql/queries/testdata
      ./connector/sql/graphql/schema/testdata
      ./metadata/internal/hasura/testdata
      ./integration/nhost
      ./integration/computedfields/testdata
    ];
  };

  tags = [ ];
  ldflags = [
    "-X main.Version=${version}"
  ];

  checkDeps = with pkgs; [
    nhost.nhost-cli
    nhost.mockgen
    nhost.oapi-codegen
    nhost.sqlc
    nhost.postgresql_18-client
  ];

  buildInputs = [ ];

  nativeBuildInputs = pkgs.lib.optionals pkgs.stdenv.hostPlatform.isDarwin [
    pkgs.apple-sdk_14
  ];
in
rec {
  check = nixops-lib.go.check {
    inherit
      src
      submodule
      ldflags
      tags
      buildInputs
      nativeBuildInputs
      checkDeps
      ;

    preCheck = ''
      export GOEXPERIMENT=jsonv2;
      export SSL_CERT_FILE=${pkgs.cacert}/etc/ssl/certs/ca-bundle.crt
    '';

    extraCheck = ''
      echo "➜ Linting the shared runner, OpenAPI and CLI docs libraries"
      golines -l --base-formatter=gofumpt internal/lib/serve internal/lib/oapi internal/lib/clidocs | diff - /dev/null
      golangci-lint run ./internal/lib/serve/... ./internal/lib/oapi/... ./internal/lib/clidocs/...
      echo "➜ Running shared runner, OpenAPI and CLI docs tests"
      go test -race -v ./internal/lib/serve ./internal/lib/oapi ./internal/lib/oapi/middleware ./internal/lib/clidocs
    '';
  };

  devShell = nixops-lib.go.devShell {
    buildInputs =
      with pkgs;
      [
        skopeo
      ]
      ++ checkDeps
      ++ buildInputs
      ++ nativeBuildInputs;

    shellHook = "export GOEXPERIMENT=jsonv2";
  };

  package =
    (nixops-lib.go.package {
      inherit
        name
        description
        version
        src
        submodule
        ldflags
        buildInputs
        nativeBuildInputs
        ;
    }).overrideAttrs
      (old: {
        env = (old.env or { }) // {
          GOEXPERIMENT = "jsonv2";
        };
      });

  dockerImage = nixops-lib.go.docker-image {
    inherit
      name
      package
      created
      version
      buildInputs
      ;

    contents = with pkgs; [
      wget # do not remove, useful for docker healthchecks
    ];
  };
}

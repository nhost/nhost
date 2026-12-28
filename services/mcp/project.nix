{
  self,
  pkgs,
  nixops-lib,
}:
let
  name = "mcp";
  description = "Nhost MCP";
  version = "0.0.0-dev";
  created = "1970-01-01T00:00:00Z";
  submodule = "services/${name}";

  # The MCP Registry proves we own the published image by pulling it and
  # checking this label against the `name` in server.json. Derive it from that
  # file so the two cannot drift apart.
  mcpServerName = (builtins.fromJSON (builtins.readFile ./server.json)).name;

  fs = pkgs.lib.fileset;

  src = fs.toSource {
    root = ../..;
    fileset = fs.unions [
      ../../go.mod
      ../../go.sum
      ../../vendor
      ../../.golangci.yaml
      ../../govulncheck.yaml
      (fs.fileFilter (f: f.hasExt "go") ../../internal/lib/graphqlschema)
      ../../internal/lib/graphqlschema/testdata
      (fs.fileFilter (f: f.hasExt "go") ./.)
      ./tools/storage_preview.html
      (fs.fileFilter (f: f.hasExt "go") ../../cli/mcp/graphql)
      (fs.fileFilter (f: f.hasExt "go") ../../internal/lib/oapi/middleware)
    ];
  };

  tags = [ ];
  ldflags = [
    "-X main.Version=${version}"
  ];

  checkDeps = with pkgs; [
  ];

  buildInputs = [ ];

  nativeBuildInputs = [ ];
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

    # The shared schema renderer is outside the service test subtree.
    extraCheck = ''
      go test ./internal/lib/graphqlschema
    '';
  };

  devShell = nixops-lib.go.devShell {
    buildInputs =
      with pkgs;
      [
      ]
      ++ checkDeps
      ++ buildInputs
      ++ nativeBuildInputs;
  };

  package = nixops-lib.go.package {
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
  };

  dockerImage = nixops-lib.go.docker-image {
    inherit
      name
      package
      created
      version
      buildInputs
      ;

    config = {
      Labels = {
        "io.modelcontextprotocol.server.name" = mcpServerName;
      };
    };
  };
}

{
  self,
  pkgs,
  nix2containerPkgs,
  nixops-lib,
}:
let
  name = "functions";
  description = "Nhost Functions Development Runtime";
  version = "0.0.0-dev";
  created = "1970-01-01T00:00:00Z";
  submodule = "services/${name}";

  fs = pkgs.lib.fileset;

  mkNodeModules =
    pnpmOpts:
    nixops-lib.js.mkNodeModules {
      name = "node-modules-${name}";
      version = "0.0.0-dev";
      src = fs.toSource {
        root = ../..;
        fileset = fs.unions [
          ../../.npmrc
          ../../package.json
          ../../pnpm-workspace.yaml
          ../../pnpm-lock.yaml
          ../../docs/patches
          ./package.json
          ./pnpm-lock.yaml
        ];
      };
      inherit pnpmOpts;
    };

  # Full node_modules including root deps (audit-ci, etc.) for check and devShell
  node_modules = mkNodeModules "--filter . --filter './${submodule}/**'";

  # Slim node_modules with only runtime deps for the Docker image. Its layer
  # digests must match whichever build lands in the cache, so the output must
  # not depend on the build: pnpm's state files embed install timestamps and
  # the temporary store path, so drop them, and the .bin shims embed the build
  # directory, whose suffix varies with concurrent builds, so point them at $out.
  node_modules_runtime = (mkNodeModules "--filter './${submodule}/**'").overrideAttrs (old: {
    installPhase = old.installPhase + ''
      rm -f $out/${submodule}/node_modules/.modules.yaml \
        $out/${submodule}/node_modules/.pnpm-workspace-state-v1.json

      grep -rlZF -- "$PWD" $out | xargs -0 -r sed -i "s|''${PWD//./\\.}|$out|g"
      if grep -rqF -- "$NIX_BUILD_TOP" $out; then
        echo "build directory still referenced in $out" >&2
        exit 1
      fi
    '';
  });

  src = fs.toSource {
    root = ../..;
    fileset = fs.unions [
      ../../.gitignore
      ../../.npmrc
      ../../biome.json
      ../../audit-ci.jsonc
      ../../package.json
      ../../pnpm-workspace.yaml
      ../../pnpm-lock.yaml
      ../../docs/patches
      ./server.js
      ./local-wrapper.js
      ./start.sh
      ./nhost-install-deps.sh
      ./tsconfig.json
      ./package.json
      ./pnpm-lock.yaml
      ./jest.config.cjs
      ./test
    ];
  };

  serverFiles = pkgs.stdenv.mkDerivation {
    pname = "${name}-server";
    inherit version;

    src = fs.toSource {
      root = ./.;
      fileset = fs.unions [
        ./server.js
        ./local-wrapper.js
        ./start.sh
        ./nhost-install-deps.sh
        ./tsconfig.json
      ];
    };

    dontBuild = true;

    installPhase = ''
      mkdir -p $out/opt/server
      cp server.js local-wrapper.js tsconfig.json $out/opt/server/
      cp start.sh nhost-install-deps.sh $out/opt/server/
      chmod +x $out/opt/server/start.sh
    '';
  };

  glibcLoader = pkgs.runCommand "glibc-loader" { } ''
    loader="${pkgs.stdenv.cc.bintools.dynamicLinker}"
    mkdir -p $out/lib64 $out/lib
    ln -s "$loader" "$out/lib64/$(basename "$loader")"
    ln -s "$loader" "$out/lib/$(basename "$loader")"
  '';

  mkDockerImage =
    {
      nodeRuntime,
      extraPaths ? [ ],
    }:
    pkgs.runCommand "image-as-dir" { } ''
      ${
        (nix2containerPkgs.nix2container.buildImage {
          inherit name created;
          tag = version;
          maxLayers = 100;

          copyToRoot = pkgs.buildEnv {
            name = "image";
            paths = [
              pkgs.fakeNss
              glibcLoader
              serverFiles
              pkgs.busybox
              nodeRuntime
              pkgs.gitMinimal
              pkgs.openssh
              pkgs.cacert
              (pkgs.writeTextFile {
                name = "tmp-file";
                text = "dummy file to generate tmpdir";
                destination = "/tmp/.keep";
              })
              (pkgs.writeTextFile {
                name = "project-dir";
                text = "";
                destination = "/opt/project/.keep";
              })
            ]
            ++ extraPaths;
          };

          config = {
            Env = [
              "TMPDIR=/tmp"
              "SSL_CERT_FILE=${pkgs.cacert}/etc/ssl/certs/ca-bundle.crt"
              "NODE_PATH=${node_modules_runtime}/${submodule}/node_modules"
              "PATH=${node_modules_runtime}/${submodule}/node_modules/.bin:${nodeRuntime}/bin:${pkgs.gitMinimal}/bin:${pkgs.openssh}/bin:/bin:/usr/bin"
              "SERVER_PATH=/opt/server"
              "NHOST_PROJECT_PATH=/opt/project"
              "NODE_OPTIONS=--enable-source-maps"
              "NPM_CONFIG_STORE_DIR=/opt/project/node_modules/.pnpm-store"
            ];
            WorkingDir = "/opt/project";
            Entrypoint = [
              "/bin/sh"
              "/opt/server/start.sh"
            ];
          };
        }).copyTo
      }/bin/copy-to dir:$out
    '';

  checkDeps = with pkgs; [ ];

  buildInputs = with pkgs; [ nhost.nodejs ];

  nativeBuildInputs = with pkgs; [
    nhost.pnpm
    cacert
  ];
in
{
  devShell = nixops-lib.js.devShell {
    inherit node_modules;

    buildInputs =
      with pkgs;
      [
      ]
      ++ checkDeps
      ++ buildInputs
      ++ nativeBuildInputs;
  };

  check = nixops-lib.js.check {
    inherit
      src
      node_modules
      submodule
      buildInputs
      nativeBuildInputs
      checkDeps
      ;
  };

  package = serverFiles;

  node22DockerImage = mkDockerImage { nodeRuntime = pkgs.nhost.nodejs_22; };
  node24DockerImage = mkDockerImage { nodeRuntime = pkgs.nhost.nodejs_24; };
  # Node >= 25 no longer bundles corepack, so add the standalone package (its
  # bins are corepack/pnpm/pnpx/yarn — no overlap with nodejs' node/npm/npx).
  # Without it, the shared install lib falls back to `npm install corepack`,
  # whose `#!/usr/bin/env node` shim fails in this minimal image (no /usr/bin/env).
  node26DockerImage = mkDockerImage {
    nodeRuntime = pkgs.nhost.nodejs_26;
    extraPaths = [ pkgs.corepack ];
  };

  nhostInstallDepsScript = pkgs.writeTextFile {
    name = "nhost-install-deps.sh";
    text = builtins.readFile ./nhost-install-deps.sh;
    executable = true;
  };
}

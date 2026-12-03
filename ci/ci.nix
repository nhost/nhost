{ pkgs }:
let
  # The path-flake check has no self.rev. Give only its test fixture a valid
  # revision so sync-ci exercises the published bundle's apply/check modes.
  sharedCI = import ./shared-ci.nix {
    inherit pkgs;
    revision = "0000000000000000000000000000000000000000";
  };
  src = pkgs.lib.fileset.toSource {
    root = ../.;
    fileset = pkgs.lib.fileset.unions [
      ../.github
      ../build/makefiles
      ../dashboard/e2e/docs-screenshots/capture.sh
      ../dashboard/e2e/docs-screenshots/compare-pngs.py
      ../dashboard/e2e/docs-screenshots/verify-screenshots.sh
      ../nixops/lib/go/go.nix
      ../services/mcp/Makefile
      ../services/functions/Makefile
      ../services/postgres/Makefile
      ./README.md
      ./sync_ci.py
      (pkgs.lib.fileset.fileFilter (f: f.hasExt "py") ./tests)
      (pkgs.lib.fileset.fileFilter (f: f.name == "biome.json" || f.name == "biome.jsonc") ../.)
      (pkgs.lib.fileset.fileFilter (f: f.name == "project.nix") ../.)
    ];
  };
in
pkgs.runCommand "check-ci"
  {
    BIOME_VERSION = pkgs.nhost.biome.version;
    CI_FILES = sharedCI.files;
    SYNC_CI = "${sharedCI.sync}/bin/sync-ci";
    nativeBuildInputs = with pkgs; [
      actionlint
      bash
      coreutils
      diffutils
      findutils
      gnugrep
      gnumake
      gnused
      jq
      (python3.withPackages (p: [
        p.pillow
        p.pyyaml
      ]))
      shellcheck
      zip
    ];
  }
  ''
    cp -r ${src}/. source
    cd source
    chmod u+w .
    mkdir .git

    # Other workflows still use newer action inputs than actionlint knows.
    # Validate exported, frontend, and project-check workflows in full.
    actionlint -config-file .github/actionlint.yaml \
      .github/workflows/wf_check.yaml \
      .github/workflows/wf_docker_push_image_ecr.yaml \
      .github/workflows/wf_deploy_vercel.yaml \
      .github/workflows/dashboard_wf_e2e_staging.yaml \
      .github/workflows/*checks.yaml
    shellcheck .github/actions/cache-nix/cache.sh dashboard/e2e/docs-screenshots/*.sh
    python3 .github/actions/cache-nix/test_cache.py
    python3 -m unittest discover -s ci/tests -p 'test_*.py'

    mkdir "$out"
  ''

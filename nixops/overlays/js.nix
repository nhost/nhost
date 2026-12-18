(
  final: prev:
  let
    # ci/tests/test_biome_version.py checks this against the Biome schema URLs.
    biome_version = "2.6.11";

    # Keep runtime overrides under `pkgs.nhost.*`. Overriding global nixpkgs
    # Node attrs taints unrelated build closures and defeats binary caches.
    mkNodejsSlim =
      {
        version,
        sha256,
        extraPatches ? [ ],
        obsoletePatches ? [ ],
      }:
      prev.${"nodejs-slim_${prev.lib.versions.major version}"}.overrideAttrs (oldAttrs: {
        inherit version;
        src = prev.fetchurl {
          url = "https://nodejs.org/dist/v${version}/node-v${version}.tar.xz";
          inherit sha256;
        };
        patches =
          builtins.filter (p: !builtins.any (name: prev.lib.hasInfix name (toString p)) obsoletePatches) (
            oldAttrs.patches or [ ]
          )
          ++ extraPatches;

        # These network tests fail only inside the macOS Nix sandbox:
        # 127.0.0.2 is denied with EPERM and the HTTPS local-port test hangs.
        checkFlags = map (
          f:
          if prev.lib.hasPrefix "CI_SKIP_TESTS=" f then
            f
            + prev.lib.optionalString final.stdenv.buildPlatform.isDarwin ",test-dgram-connect-sync,test-https-connect-localport"
          else
            f
        ) oldAttrs.checkFlags;
      });

    # Reuse nixpkgs' wrapper, including each release's bundled npm/corepack.
    # Unwrap nixpkgs' `lib.warn` from `nodejs.src` for source consumers.
    mkNodejs =
      nodejs-slim:
      (prev.${"nodejs_${prev.lib.versions.major nodejs-slim.version}"}.override {
        inherit nodejs-slim;
      }).overrideAttrs
        (oldAttrs: {
          passthru = oldAttrs.passthru // {
            inherit (nodejs-slim) src;
          };
        });
  in
  rec {
    nodejs-slim_22 = mkNodejsSlim {
      version = "22.24.0";
      sha256 = "96126a642227a60dc2c2b30d8ded771141da9e126903618e6ce2a6ac6d452102";
    };
    nodejs-slim_24 = mkNodejsSlim {
      version = "24.24.0";
      sha256 = "8ee4652b61182ed3770d20d2d2e3ac9cdab571328ebd3f0289359ae2392fbbdd";
      # nixpkgs links libuv 1.53, which accepts full-length IPv6 addresses
      # with a zone. Node 26 already includes nodejs/node#67002.
      extraPatches = [
        (prev.fetchpatch2 {
          url = "https://github.com/nodejs/node/commit/62b471723d60845d6f094a41348d59d59faf4246.patch?full_index=1";
          hash = "sha256-SotZ/fjslQLIqJ5z5bUFCZ2t+tD3tuGLLK/rN29auYo=";
        })
      ];
    };
    nodejs-slim_26 = mkNodejsSlim {
      version = "26.15.1";
      sha256 = "d8c56403ffefb6540335541eb03261a3bb107ada6f4f5798b39890f35556e1f7";
      # Node 26.15.1 already includes the histogram 0.12.1 fixes.
      obsoletePatches = [ "9f57d91e42c7400cf0a5d22ea2aface1e9077531" ];
    };

    nodejs_22 = mkNodejs nodejs-slim_22;
    nodejs_24 = mkNodejs nodejs-slim_24;
    nodejs_26 = mkNodejs nodejs-slim_26;
    nodejs-slim = nodejs-slim_24;
    nodejs = nodejs_24;

    vercel = final.callPackage ./vercel { };

    pnpm =
      (prev.pnpm_12.override {
        version = "12.29.0";
        srcHash = "sha256-GreiM4BOUwhrc27c1GBM+zoJFLFI3O3w1jEZiP6S5g0=";
        cargoHash = "sha256-eNb1BbI4lKJxiL3+l1J6AfVy+mkXVFdfrCLK2P07nTo=";
        # The security fixes backported to 12.9.0 are included upstream.
        patches = [ ];
        cargoPatches = [ ];
      }).overrideAttrs
        (oldAttrs: {
          # The nixpkgs Cargo hook makes zstd-sys look up libzstd via pkg-config.
          buildInputs = oldAttrs.buildInputs ++ [ final.zstd ];
        });

    biome = final.biome.overrideAttrs (
      finalAttrs: previousAttrs: {
        version = biome_version;

        src = final.fetchFromGitHub {
          owner = "biomejs";
          repo = "biome";
          rev = "@biomejs/biome@${biome_version}";
          hash = "sha256-kztBqtpbAa8oOZcH5RzfOGR4HsX5pJLxJ+wtN0/vX+A=";
        };

        cargoDeps = final.rustPlatform.fetchCargoVendor {
          inherit (finalAttrs) pname version src;
          hash = "sha256-UPO/MwMEHY3NyHW8YsSdakEgrAgLSvcmsHItaWRLk6A=";
        };

        # Biome's CI runs its test suite for every release; we only need the
        # binary. Since 2.6 the biome_cli tests need about 8-10 GB of RAM per
        # target to compile, which our 16 GB runner can't spare, and a test
        # that starts an HTTP server fails in the macOS build sandbox.
        doCheck = false;
      }
    );

    # Pinned to match dashboard/package.json's @playwright/test; Chromium only.
    playwright-driver =
      let
        # The driver is a copy of the inner npm build. Override that build,
        # not just the version and src on the outer copy.
        driver =
          (prev.callPackage (prev.path + "/pkgs/development/web/playwright/driver.nix") {
            buildNpmPackage =
              args:
              prev.buildNpmPackage (
                args
                // rec {
                  version = "1.66.1";
                  src = prev.fetchFromGitHub {
                    owner = "Microsoft";
                    repo = "playwright";
                    rev = "v${version}";
                    hash = "sha256-5cAfF19tW3CgEpExj0CPM2HYC/Mr3eLyknX3bN8c/hQ=";
                  };
                  npmDepsHash = "sha256-EPtcKJBgD7coBfIIj5GyeayH3dluWa9HkUcm2p2P/0c=";
                }
              );
          }).playwright-core;

        chromiumRevision = "1260";
        chromiumVersion = "161.0.8219.4";
        inherit (prev.stdenv.hostPlatform) system isLinux;
        platform =
          {
            x86_64-linux = "linux64";
            aarch64-linux = "linux-arm64";
            aarch64-darwin = "mac-arm64";
          }
          .${system};

        # Linux needs nixpkgs' ELF patching and wrapper; Darwin uses the archive as-is.
        browser =
          component: binary: hashes:
          let
            src = prev.fetchzip {
              url = "https://cdn.playwright.dev/builds/cft/${chromiumVersion}/${platform}/${binary}-${platform}.zip";
              stripRoot = isLinux && binary == "chrome";
              hash = hashes.${platform};
            };
          in
          if isLinux then
            driver.components.${component}.overrideAttrs (_: {
              inherit src;
            })
          else
            src;

        browsers = prev.linkFarm "playwright-browsers" {
          "chromium-${chromiumRevision}" = browser "chromium" "chrome" {
            linux64 = "sha256-+WvEvuHW0N4mLBj6W4S/aOpHYQKZelA6hAMvm0H5nq8=";
            linux-arm64 = "sha256-gGNuybqVqeovunpVpa+dxIsIW7cImHiEdqnohJCl184=";
            mac-arm64 = "sha256-qNcESJ1pNKZN6/VcS2zl/32yqTN7U1E8cVEm+PR1Kxw=";
          };
          "chromium_headless_shell-${chromiumRevision}" =
            browser "chromium-headless-shell" "chrome-headless-shell"
              {
                linux64 = "sha256-kGQaXNm/B7d/oaRlcJixfL9LZDy+YG1G8PBjDF61THA=";
                linux-arm64 = "sha256-9TJMSLAYlfJEJWhNDpRo/N/ImHF9to0W0Vrmbk/l/w8=";
                mac-arm64 = "sha256-RBm2Y0/3Q023tkelC9s4IX896LN35d4Qyuyhab+JBUk=";
              };
          "ffmpeg-1013" = driver.components.ffmpeg;
        };
      in
      driver.overrideAttrs (old: {
        passthru = old.passthru // {
          inherit browsers;
        };
      });
  }
)

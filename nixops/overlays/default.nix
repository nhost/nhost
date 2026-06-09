final: prev: {
  # Everything Nhost pins or builds from source lives under `pkgs.nhost.*`.
  # This Nhost overlay deliberately exports nothing else; the nixops check
  # guards its top-level API against accidentally shadowing nixpkgs inputs.
  nhost = {
    # Build Certbot, ACME and the Route 53 plugin from the same release.
    certbot-full =
      let
        python = prev.python3.override {
          self = python;
          packageOverrides = _: super: {
            josepy = super.josepy.overridePythonAttrs (_: rec {
              version = "2.4.0";
              src = final.fetchFromGitHub {
                owner = "certbot";
                repo = "josepy";
                tag = "v${version}";
                hash = "sha256-DHuBUOlJk8c/gp5sIvujpNBiHcCaCWr44RZKNDTQ8kg=";
              };
            });
            certbot = super.certbot.overridePythonAttrs (_: rec {
              version = "5.12.1";
              src = final.fetchFromGitHub {
                owner = "certbot";
                repo = "certbot";
                tag = "v${version}";
                hash = "sha256-ecg3i8qAT3lN2Ujpq5rMzfL0FWau4y+C3CKbejdKUIc=";
              };
              doCheck = false;
            });
          };
        };
      in
      python.pkgs.certbot.withPlugins (p: [ p.certbot-dns-route53 ]);

    clamav = prev.clamav.overrideAttrs (
      finalAttrs: previousAttrs: {
        version = "1.5.5";

        src = final.fetchurl {
          url = "https://www.clamav.net/downloads/production/clamav-${finalAttrs.version}.tar.gz";
          hash = "sha256-kChGROVWhzLBX8T0MS/Q8JrBTBTlsp+6OQnU2k4oGx4=";
        };
      }
    );

    nhost-cli = final.callPackage ./nhost-cli.nix { inherit final; };

    pi-agent = final.callPackage ./pi-agent.nix { inherit final; };
  }
  // import ./go.nix final prev
  // import ./js.nix final prev
  // import ./postgres.nix final prev
  // import ./swift.nix final prev;
}

final: prev:
let
  fs = final.lib.fileset;
in
rec {
  # Go toolchain pinned ahead of nixpkgs, exposed only under `pkgs.nhost.*`
  # (see default.nix). Deliberately NOT exported as global `go` /
  # `buildGoModule`: overriding those globally taints every nixpkgs package
  # with go in its build closure (even libcap), forcing source rebuilds of
  # huge dependency cones instead of substituting them from cache.nixos.org.
  go = prev.go_1_27.overrideAttrs (
    finalAttrs: previousAttrs: rec {
      version = "1.27.5";

      src = final.fetchurl {
        url = "https://go.dev/dl/go${version}.src.tar.gz";
        sha256 = "sha256-cri6xmlmaxpycG8HA7q/iTbzFhg6/UzcR5rbKlmzR3k=";
      };

    }
  );

  buildGoModule = prev.buildGoModule.override { inherit go; };

  # v2 drops the path:rule:line ignore format used by tools/betterleaks and CI.
  betterleaks = final.nhost.buildGoModule rec {
    pname = "betterleaks";
    version = "1.10.1";
    src = final.fetchFromGitHub {
      owner = "betterleaks";
      repo = "betterleaks";
      rev = "v${version}";
      sha256 = "sha256-27u8JVp6KRfY9ZFTdN7dSooW4nt6dCDhfjFSU3YKajE=";
    };
    vendorHash = "sha256-ro62XSWPEXLWxbs2iLZahlcZOaEYCLUZerat0PPtg34=";
    subPackages = [ "." ];
    env.CGO_ENABLED = 0;
    ldflags = [
      "-s"
      "-w"
      "-X=github.com/betterleaks/betterleaks/version.Version=${version}"
    ];
    doCheck = false;
    meta = with final.lib; {
      description = "Find leaked secrets in git history, files and more";
      homepage = "https://github.com/betterleaks/betterleaks";
      license = licenses.mit;
      maintainers = [ "@nhost" ];
      mainProgram = "betterleaks";
    };
  };

  mcp-publisher = final.nhost.buildGoModule rec {
    pname = "mcp-publisher";
    version = "1.8.36";

    src = final.fetchFromGitHub {
      owner = "modelcontextprotocol";
      repo = "registry";
      rev = "v${version}";
      hash = "sha256-yUr1oVCy/zUD+PGDTRYNDLRymE9HwOXBgQ2fa72RUKo=";
    };

    vendorHash = "sha256-i7HzdLWYvZDUY9X/4qfSeuUb7mINZTT09SIgZ0a7UDg=";
    subPackages = [ "cmd/publisher" ];
    env.CGO_ENABLED = 0;

    ldflags = [
      "-s"
      "-w"
      "-X=main.Version=${version}"
      "-X=main.GitCommit=v${version}"
      "-X=main.BuildTime=1970-01-01T00:00:00Z"
    ];

    postInstall = ''
      mv "$out/bin/publisher" "$out/bin/mcp-publisher"
    '';

    doCheck = false;
    doInstallCheck = true;
    installCheckPhase = ''
      runHook preInstallCheck
      "$out/bin/mcp-publisher" --version 2>&1 | grep -F "mcp-publisher ${version}"
      runHook postInstallCheck
    '';

    meta = with final.lib; {
      description = "CLI for publishing MCP servers to the official MCP Registry";
      homepage = "https://github.com/modelcontextprotocol/registry";
      license = licenses.asl20;
      maintainers = [ "@nhost" ];
      mainProgram = "mcp-publisher";
    };
  };

  mockgen = final.nhost.buildGoModule rec {
    pname = "mockgen";
    version = "0.6.0";

    src = final.fetchFromGitHub {
      owner = "uber-go";
      repo = "mock";
      tag = "v${version}";
      hash = "sha256-gYUL+ucnKQncudQDcRt8aDqM7xE5XSKHh4X0qFrvfGs=";
    };

    vendorHash = "sha256-Cf7lKfMuPFT/I1apgChUNNCG2C7SrW7ncF8OusbUs+A=";

    subPackages = [ "mockgen" ];

    ldflags = [
      "-X=main.version=${version}"
      "-X=main.date=1970-01-01T00:00:00Z"
      "-X=main.commit=${src.rev}"
    ];

    doInstallCheck = true;

    meta = {
      description = "Mocking framework for the Go programming language";
      homepage = "https://github.com/uber-go/mock";
      changelog = "https://github.com/uber-go/mock/blob/v${version}/CHANGELOG.md";
      mainProgram = "mockgen";
    };
  };

  golangci-lint = final.nhost.buildGoModule rec {
    pname = "golangci-lint";
    version = "2.16.0";
    src = final.fetchFromGitHub {
      owner = "golangci";
      repo = "golangci-lint";
      rev = "v${version}";
      sha256 = "sha256-MV8BIrJuQ+mmWYJtqPtbE9uoAO6L2aWWUa3YtKSJMRs=";
    };
    vendorHash = "sha256-WOcX/P3RmGvyDFk7kNF/AcBGQSQRkE+CyCcqaFGNUgc=";
    subPackages = [ "cmd/golangci-lint" ];
    ldflags = [
      "-s"
      "-w"
      "-X main.version=${version}"
      "-X main.commit=v${version}"
      "-X main.date=19700101-00:00:00"
    ];
    doCheck = false;
  };

  golines = final.nhost.buildGoModule rec {
    pname = "golines";
    version = "0.16.1";
    src = final.fetchFromGitHub {
      owner = "golangci";
      repo = "golines";
      rev = "v${version}";
      sha256 = "sha256-3oLSlwKaJQVtM2INiU56WaCGsEzDVDLxiahBN+3IzkY=";
    };
    vendorHash = "sha256-MCoRDIG3M+xtgaY6/7W066ZxTarMV5bo/lUtxiHeNfs=";
    meta = with final.lib; {
      description = "A golang formatter that fixes long lines";
      homepage = "https://github.com/golangci/golines";
      maintainers = [ "nhost" ];
      platforms = platforms.linux ++ platforms.darwin;
    };
  };

  govulncheck = final.nhost.buildGoModule rec {
    pname = "govulncheck";
    version = "1.11.0";
    src = final.fetchFromGitHub {
      owner = "golang";
      repo = "vuln";
      rev = "v${version}";
      sha256 = "sha256-4PnN2EiWoTaKhjTfb53apEKACj4Pn5Tpo24OWaXRuOo=";
    };
    vendorHash = "sha256-5ynuZoQWrj/cS7k3XUCEXX6jx/k3lqdJzkzNs7qiEvA=";
    subPackages = [ "cmd/govulncheck" ];
    doCheck = false;
  };

  gqlgen =
    (prev.gqlgen.override { inherit (final.nhost) buildGoModule; }).overrideAttrs
      (oldAttrs: rec {
        version = "0.17.98";
        src = final.fetchFromGitHub {
          owner = "99designs";
          repo = "gqlgen";
          rev = "v${version}";
          sha256 = "sha256-GdsuSR4rY83ZPlYIq/ZSAdJbCVur2hpCN+mxSA4b0Ks=";
        };
        vendorHash = "sha256-Nrn/0PTyxP4Y0zW3SjIvqyJ8U392uFzE6RMe/OYDybQ=";
        doCheck = false;
      });

  gqlgenc = final.nhost.buildGoModule rec {
    pname = "gqlgenc";
    version = "0.50.0";
    src = final.fetchFromGitHub {
      owner = "gqlgo";
      repo = pname;
      rev = "v${version}";
      sha256 = "sha256-6N2inFMEyS4P0jSsCbGAhAIhswojqgzwTJmHBZNXVvI=";
    };
    vendorHash = "sha256-5M5Eq0KAUCeWpVsIMEcTcPg5GieK12IhOvvdDlV/o/0=";
    doCheck = false;
    subPackages = [ "./." ];
    meta = with final.lib; {
      description = "This is Go library for building GraphQL client with gqlgen";
      homepage = "https://github.com/gqlgo/gqlgenc";
      license = licenses.mit;
      maintainers = [ "@nhost" ];
    };
  };

  govulncheck-wrapper = final.nhost.buildGoModule {
    pname = "govulncheck-wrapper";
    version = "0.0.0-dev";
    src = fs.toSource {
      root = ../..;
      fileset = fs.unions [
        ../../go.mod
        ../../go.sum
        ../../vendor
        (fs.fileFilter (f: f.hasExt "go") ../../tools/govulncheck-wrapper)
      ];
    };
    vendorHash = null;
    subPackages = [ "tools/govulncheck-wrapper" ];
    doCheck = false;
  };

  sqlc = prev.sqlc.overrideAttrs (oldAttrs: rec {
    postInstall = "";
    doInstallCheck = false;
  });

  oapi-codegen = prev.oapi-codegen.overrideAttrs (oldAttrs: rec {
    version = "2.9.0";
    src = final.fetchFromGitHub {
      owner = "oapi-codegen";
      repo = "oapi-codegen";
      rev = "v${version}";
      hash = "sha256-lBfYZTr3YEwVsQO8YZ+z+5nmLlB9ehJWvUrrxUHM7AU=";
    };
    vendorHash = "sha256-AgFmVUnSmstfe1l4leS+3Dt8eL3Lercj1+6MuWsjvqY=";
  });
}

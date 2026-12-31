## [cli@1.56.0] - 2026-12-31

### 🚀 Features

- *(mcp)* Search schemas and limit operation depth (#5628)
- *(cli)* Search Cloud GraphQL names and descriptions offline (#5630)
- *(cli)* Expose Cloud and project schema discovery through MCP (#5631)


### 🐛 Bug Fixes

- *(cli)* Document the MCP migrate body and reject malformed ones (#5580)
- *(cli)* Ignore argument descriptions in structural schema diffs (#5625)


### ⚙️ Miscellaneous Tasks

- *(cli)* Bump references to 1.55.0
- *(nixos)* Bump nixpkgs and go mod (#5602)
- *(dashboard)* Bump references to 3.16.0
- *(cli)* Update schema and versions (#5623)
- *(cli)* Regenerate bindings (#5634)
- *(dashboard)* Bump references to 3.17.0
- *(dashboard)* Bump references to 3.18.0
- *(cli)* Regenerate bindings (#5666)

## [cli@1.55.0] - 2026-12-15

### 🚀 Features

- *(cli)* Add nhost cloud graphql request and schema (#5373)


### 🐛 Bug Fixes

- *(cli)* Don't reuse refresh tokens when CLI commands run in parallel (#5372)
- *(cli)* Add project create/delete to Cloud schema (#5563)


### ⚙️ Miscellaneous Tasks

- *(cli)* Bump references to 1.54.2
- *(dashboard)* Bump references to 3.15.0

## [cli@1.54.2] - 2026-12-09

### 🐛 Bug Fixes

- *(cli)* Fix local Run startup order and command handling (#5553)


### ⚙️ Miscellaneous Tasks

- *(cli)* Bump references to 1.54.1

## [cli@1.54.1] - 2026-12-09

### 🐛 Bug Fixes

- *(cli)* Start Run services after project initialization (#5537)


### ⚙️ Miscellaneous Tasks

- *(cli)* Bump references to 1.54.0
- *(dashboard)* Bump references to 3.14.0
- *(cli)* Regenerate bindings (#5528)

## [cli@1.54.0] - 2026-12-01

### 🚀 Features

- *(cli)* Add `nhost info`  (#5341)


### 🐛 Bug Fixes

- *(constellation)* Keep default-only inserts for generated columns (#5377)


### ⚙️ Miscellaneous Tasks

- *(cli)* Bump references to 1.53.0
- *(dashboard)* Bump references to 3.10.0
- *(dashboard)* Bump references to 3.10.1
- *(cli)* Update schema (#5420)
- *(cli)* Update bindings and certs (#5429)
- *(dashboard)* Bump references to 3.11.0
- *(dashboard)* Bump references to 3.11.1
- *(cli)* Regenerate bindings (#5468)
- *(dashboard)* Bump references to 3.12.0
- *(dashboard)* Bump references to 3.13.0
- *(dashboard)* Bump references to 3.13.1


### Chore

- *(deps)* Bump mcp-go and otel (#5449)
- *(deps)* Update vulnerable dependencies (#5410)

## [cli@1.53.0] - 2026-11-11

### 🚀 Features

- *(cli)* Support auth.method.otp.sms configuration (#5310)


### 🐛 Bug Fixes

- *(cli)* Enforce MCP allowlist on scalar root fields and fragments (#5362)


### ⚙️ Miscellaneous Tasks

- *(cli)* Bump references to 1.52.2
- *(ci)* Update dependencies due to CVEs (#5307)
- *(dashboard)* Bump references to 3.9.0

## [cli@1.52.2] - 2026-10-26

### 🐛 Bug Fixes

- *(cli)* Stop querying workspaces and refresh cloud schema (#5286)


### ⚙️ Miscellaneous Tasks

- *(cli)* Bump references to 1.52.1
- *(dashboard)* Bump references to 3.8.1

## [cli@1.52.1] - 2026-10-23

### 🐛 Bug Fixes

- *(cli)* Filter psql guards from initial migration (#5181)


### ⚙️ Miscellaneous Tasks

- *(cli)* Bump references to 1.52.0
- *(dashboard)* Bump references to 3.7.1
- *(dashboard)* Bump references to 3.8.0
- *(cli)* Update schema (#5234)
- *(functions)* Bump references to 2.3.3

## [cli@1.52.0] - 2026-10-14

### 🚀 Features

- *(postgres)* Expose WAL and extension configuration (#5080)
- *(cli)* Added support for ca-central-1 (#5171)


### 🐛 Bug Fixes

- *(cli)* Use spec-compliant annotations for MCP resources (#5138)


### ⚙️ Miscellaneous Tasks

- *(cli)* Bump references to 1.51.2
- *(cli)* Use production to generate bindings instead of staging for stability (#5119)
- *(cli)* Update certs (#5174)
- *(dashboard)* Bump references to 3.7.0


### Chore

- *(deps)* Bump go and govulncheck (#5162)

## [cli@1.51.2] - 2026-09-30

### ⚙️ Miscellaneous Tasks

- *(cli)* Bump references to 1.51.1
- *(postgres)* Generate extension reference (#5024)
- *(functions)* Bump references to 2.3.2
- *(dashboard)* Bump references to 3.6.0
- *(cli)* Update schema and versions (#5088)


### Chore

- *(deps)* Update vulnerable dependencies (#5087)

## [cli@1.51.1] - 2026-09-16

### ⚙️ Miscellaneous Tasks

- *(cli)* Bump references to 1.51.0
- *(cli)* Change cli_wf_release runner so provenance check doesn't … (#4994)
- *(functions)* Bump references to 2.3.0
- *(functions)* Bump references to 2.3.1

## [cli@1.51.0] - 2026-09-12

### 🚀 Features

- *(cli)* Added support for ap-southeast-2 and eu-north-1 (#4832)


### 🐛 Bug Fixes

- *(docs)* Update cli install instructions (#4879)
- *(cli)* Fix broken rootless docker/podman because uid:gid is set (#4778)


### ⚙️ Miscellaneous Tasks

- *(cli)* Bump references to 1.50.2
- *(dashboard)* Bump references to 3.4.0
- *(dashboard)* Bump references to 3.4.1
- *(dashboard)* Bump references to 3.5.0
- *(dashboard)* Bump references to 3.5.1
- *(dashboard)* Bump references to 3.5.2
- *(cli)* Update certs (#4929)
- *(cli)* Update schema (#4941)
- *(dashboard)* Bump references to 3.5.3
- *(nixops)* Bump Go to 1.27 (#4887)
- *(cli)* Mirror third party images (#4986)


### Chore

- *(deps)* Update vulnerable dependencies (#4928)

## [cli@1.50.2] - 2026-08-12

### 🐛 Bug Fixes

- *(cli)* Add body to echo example (#4806)


### ⚙️ Miscellaneous Tasks

- *(cli)* Bump references to 1.50.1
- *(dashboard)* Bump references to 3.3.0
- *(cli)* Update functions validation (#4745)

## [cli@1.50.1] - 2026-07-28

### 🐛 Bug Fixes

- *(cli)* SELinux bind mount label (#4720)
- *(dashboard)* Route local migration API requests correctly (#4730)


### ⚙️ Miscellaneous Tasks

- *(cli)* Bump references to 1.50.0
- *(dashboard)* Bump references to 3.1.0
- *(dashboard)* Bump references to 3.2.0
- *(functions)* Bump references to 2.2.0
- *(dashboard)* Bump references to 3.2.1

## [cli@1.50.0] - 2026-07-17

### 🚀 Features

- *(constellation)* Set up proxying to hasura at the application layer (#4456)
- *(cli)* Publish CLI to npm registry (#4527)
- *(docs)* Update cli quickstart, cli commands ref, cli platform pages (#4564)


### 🐛 Bug Fixes

- *(internal/lib)* Consolidate / improve middleware into shared internal/lib/oapi (#4513)
- *(cli)* Correct broken Auth and Storage links in README (#4524)
- *(cli)* Route container-to-container traffic via traefik aliases (#4587)
- *(cli)* Make sure local files belong to the user running nhost (#4538)


### ⚙️ Miscellaneous Tasks

- *(cli)* Bump references to 1.49.0
- *(nixops)* Scope pinned toolchain overlays (#4506)
- *(dashboard)* Bump references to 2.66.0
- *(nixops)* Bump oapi-codegen (#4523)
- *(cli)* Update graphql types (#4586)
- *(dashboard)* Bump references to 3.0.0
- *(cli)* Automate wildcard certificate DNS challenges (#4678)

## [cli@1.49.0] - 2026-06-05

### 🚀 Features

- *(constellation)* Support multi-row nested array-relationship inserts (#4362)


### 🐛 Bug Fixes

- *(constellation)* Nested array inserts with parent-referencing perms (#4370)
- *(constellation)* Accept Content-Type variants on POST /graphql and default to application/json (#4374)
- *(constellation)* Run insert-check after INSERT when payload omits referenced cols (#4384)


### ⚙️ Miscellaneous Tasks

- *(cli)* Bump references to 1.48.0
- *(nixops)* Drop nix-filter input in favor of pkgs.lib.fileset (#4377)
- *(nixops)* Fix repo after bumping nixpkgs (#4394)
- *(dashboard)* Bump references to 2.64.0
- *(dashboard)* Bump references to 2.65.0
- *(dashboard)* Bump references to 2.65.1

## [cli@1.48.0] - 2026-05-26

### 🚀 Features

- *(cli)* Port schema tooling to the CLI from constellation (#4348)


### 🐛 Bug Fixes

- *(constellation)* Support composite keys on relationships (#4355)


### ⚙️ Miscellaneous Tasks

- *(cli)* Bump references to 1.47.0
- *(dashboard)* Bump references to 2.63.1

## [cli@1.47.0] - 2026-05-25

### 🚀 Features

- *(cli)* Added support for constellation (#4345)


### ⚙️ Miscellaneous Tasks

- *(cli)* Bump references to 1.46.0
- *(ci)* Minor changes to go linter to reduce noise (#4329)
- *(ci)* Automate fixing dependencies (#4337)


### Chore

- *(deps)* Update various packages due to CVEs (#4328)
- *(deps)* Bump x/net due to vulns (#4336)

## [cli@1.46.0] - 2026-05-19

### 🚀 Features

- *(cli)* Embed email templates instead of fetching at runtime (#4273)
- *(cli)* Harden local configserver against cross-origin and exfil access (#4302)


### 🐛 Bug Fixes

- *(ci)* Make build and check work on NixOS (#4234)
- *(ci)* Use the environment NHOST_PAT directly (#4246)
- *(cli)* Create install path if it doesn't exist (#4256)
- *(cli)* Use `$$` when `$` is in an env var for Docker Compose (#4160)


### ⚙️ Miscellaneous Tasks

- *(cli)* Bump references to 1.45.0 (#4219)
- *(cli)* Update schema (#4288)
- *(dashboard)* Bump references to 2.63.0

## [cli@1.45.0] - 2026-04-30

### 🚀 Features

- *(cli)* Allow filtering function logs by regex (#4193)
- *(dashboard)* Serverless functions view (#4141)
- *(functions)* Reuse esbuild context to lower memory usage (#4211)


### 🐛 Bug Fixes

- *(deps)* Bump up uuid, Astro and xmldom due to CVEs (#4187)


### ⚙️ Miscellaneous Tasks

- *(functions)* Bump references to 2.1.0 (#4218)

## [cli@1.44.0] - 2026-04-20

### 🚀 Features

- *(auth)* Allow disabling auto-signup (#4168)
- *(cli)* Add support for logs and update functions to new v2 (#4159)


### ⚙️ Miscellaneous Tasks

- *(ci)* Bump version references as part of the changelog (#4169)

## [cli@1.43.1] - 2026-04-17

### ⚙️ Miscellaneous Tasks

- *(cli)* Bump versions (#4165)

## [cli@1.43.0] - 2026-04-14

### 🚀 Features

- *(cli)* Allow deploying using the cli/github actions (#4139)


### ⚙️ Miscellaneous Tasks

- *(ci)* Added a small wrapper around govulncheck to allow filtering some CVEs (#4112)
- *(nixops)* Bump go due to cves (#4124)
- *(cli)* Bump nhost/dashboard to 2.59.0 (#4135)

## [cli@1.42.1] - 2026-03-31

### 🐛 Bug Fixes

- *(cli)* Restore PAT login by separating refresh token mechanisms (#4098)

## [cli@1.42.0] - 2026-03-30

### 🚀 Features

- *(cli)* Login via oauth2 (#4089)


### ⚙️ Miscellaneous Tasks

- *(cli)* Update schema and certs (#4097)
- *(cli)* Bump nhost/dashboard to 2.55.0 (#4090)

## [cli@1.41.1] - 2026-03-28

### 🐛 Bug Fixes

- *(cli)* Add aliases matching internal cloud services (#4076)


### ⚙️ Miscellaneous Tasks

- *(cli)* Bump schema (#4084)

## [cli@1.41.0] - 2026-03-26

### 🚀 Features

- *(cli)* Add run service volume overrides for local dev (#4047)
- *(stripe-graphql-js)* Update dependencies and modernize build (#3664)


### 🐛 Bug Fixes

- *(cli)* Forward stdin to Hasura CLI wrapper for interactive navigation (#4046)
- *(cli)* Require initialized project before running config pull (#4045)
- *(cli)* Remove possibility to bind mcp server to a port for security reasons (#4060)

## [cli@1.40.0] - 2026-03-25

### 🚀 Features

- *(cli)* Add default MCP config for local development (#4036)

## [cli@1.39.0] - 2026-03-20

### 🚀 Features

- *(dashboard)* Allow configuring allowedCIDRs (#4029)


### 🐛 Bug Fixes

- *(cli)* Conditionally enable storage URL based on port exposure (#4033)


### ⚙️ Miscellaneous Tasks

- *(cli)* Bump nhost/dashboard to 2.54.0 (#4031)

## [cli@1.38.4] - 2026-03-18

### ⚙️ Miscellaneous Tasks

- *(cli)* Bump schema (#4020)
- *(cli)* Bump nhost/dashboard to 2.53.0 (#4009)
- *(cli)* Bump schema (#4023)

## [cli@1.38.3] - 2026-03-13

### ⚙️ Miscellaneous Tasks

- *(cli)* Update schema (#3999)

## [cli@1.38.2] - 2026-03-11

### ⚙️ Miscellaneous Tasks

- *(cli)* Bump nhost/dashboard to 2.52.0 (#3945)

## [cli@1.38.1] - 2026-03-08

### ⚙️ Miscellaneous Tasks

- *(ci)* Added brew and nix installation methods for the cli (#3975)
- *(cli)* Fix formula name for brew (#3977)
- *(cli)* Update certs (#3979)

## [cli@1.38.0] - 2026-02-19

### 🚀 Features

- *(auth)* Added oauth2/oidc provider functionality (#3922)


### 🐛 Bug Fixes

- *(docs)* Fix CLI reference documentation (#3895)
- *(nixops)* Bump go to 1.26.0 (#3907)


### ⚙️ Miscellaneous Tasks

- *(cli)* Bump nhost/dashboard to 2.50.0 (#3919)

## [cli@1.37.0] - 2026-02-05

### 🚀 Features

- *(docs)* Release starlight (#3877)


### ⚙️ Miscellaneous Tasks

- *(cli)* Bump nhost/dashboard to 2.47.0 (#3884)

## [cli@1.36.0] - 2026-02-02

### 🚀 Features

- *(cli)* Added mcp tool to list documentation (#3863)


### 🐛 Bug Fixes

- *(cli)* Use astro docs as source (#3859)
- *(cli)* Bump schema (#3872)


### ⚙️ Miscellaneous Tasks

- *(cli)* Bump nhost/dashboard to 2.46.3 (#3800)

## [cli@1.35.0] - 2026-01-28

### 🚀 Features

- *(docs)* Document functions logging (#3793)
- *(nixops)* Update nixpkgs (#3808)
- *(cli)* Embed documentation in the binary and add subcommands and MCP tools to search/retrieve (#3836)


### ⚙️ Miscellaneous Tasks

- *(cli)* Update certs (#3791)
- *(cli)* Update dev/local certs (#3843)

## [cli@1.34.12] - 2025-12-23

### Chore

- *(deps)* Udpate nhost schema (#3779)

## [cli@1.34.11] - 2025-12-18

### 🐛 Bug Fixes

- *(cli)* Bump schema (#3763)


### ⚙️ Miscellaneous Tasks

- *(cli)* Bump nhost/dashboard to 2.44.1 (#3739)

## [cli@1.34.10] - 2025-12-16

### 🐛 Bug Fixes

- *(cli)* Cmd-shell in a single parameter (#3760)

## [cli@1.34.9] - 2025-12-01

### ⚙️ Miscellaneous Tasks

- *(cli)* Bump nhost/dashboard to 2.43.0 (#3719)
- *(cli)* Update certs (#3726)

## [cli@1.34.8] - 2025-11-19

### 🐛 Bug Fixes

- *(cli)* Update traefik (#3710)

## [cli@1.34.7] - 2025-11-13

### ⚙️ Miscellaneous Tasks

- *(cli)* Bump nhost/dashboard to 2.42.0 (#3693)

## [cli@1.34.6] - 2025-11-13

### 🐛 Bug Fixes

- *(cli)* Mcp: specify items type for arrays in tools (#3687)


### ⚙️ Miscellaneous Tasks

- *(cli)* Update bindings (#3689)

## [cli@1.34.5] - 2025-11-06

### ⚙️ Miscellaneous Tasks

- *(nixops)* Bump go to 1.25.3 and nixpkgs due to CVEs (#3652)
- *(cli)* Udpate certs and schema (#3675)
- *(cli)* Bump nhost/dashboard to 2.41.0 (#3669)

# Changelog

All notable changes to this project will be documented in this file.

## [cli@1.34.4] - 2025-10-28

### 🐛 Bug Fixes

- *(cli)* Update NEXT_PUBLIC_NHOST_HASURA_MIGRATIONS_API_URL correctly (#3643)

## [cli@1.34.3] - 2025-10-27

### ⚙️ Miscellaneous Tasks

- *(cli)* Update schema (#3622)
- *(cli)* Bump nhost/dashboard to 2.40.0 (#3629)

## [cli@1.34.2] - 2025-10-20

### ⚙️ Miscellaneous Tasks

- *(cli)* Minor fix to download script when specifying version (#3602)
- *(cli)* Update schema (#3613)

## [cli@1.34.1] - 2025-10-13

### 🐛 Bug Fixes

- *(cli)* Remove references to mcp-nhost (#3575)
- *(cli)* Workaround os.Rename issues when src and dst are on different partitions (#3599)


### ⚙️ Miscellaneous Tasks

- *(auth)* Change some references to deprecated hasura-auth (#3584)
- *(docs)* Udpated README.md and CONTRIBUTING.md (#3587)

## [cli@1.34.0] - 2025-10-09

### 🚀 Features

- *(cli)* Added mcp server functionality from mcp-nhost (#3550)
- *(cli)* Mcp: move configuration to .nhost folder and integrate cloud credentials (#3555)
- *(cli)* Mcp: added support for environment variables in the configuration (#3556)
- *(cli)* MCP refactor and documentation prior to official release (#3571)


### 🐛 Bug Fixes

- *(dashboard)* Remove NODE_ENV from restricted env vars (#3573)


### ⚙️ Miscellaneous Tasks

- *(nixops)* Update nhost-cli (#3554)
- *(cli)* Bump nhost/dashboard to 2.38.4 (#3539)

## [cli@1.33.0] - 2025-10-02

### 🚀 Features

- *(cli)* Migrate from urfave/v2 to urfave/v3 (#3545)


### 🐛 Bug Fixes

- *(cli)* Disable tls on AUTH_SERVER_URL when auth uses custom port (#3549)
- *(cli)* Fix breaking change in go-getter dependency (#3551)


### ⚙️ Miscellaneous Tasks

- *(cli)* Update certs (#3552)

## [cli@1.32.2] - 2025-10-01

### ⚙️ Miscellaneous Tasks

- *(cli)* Remove hasura- prefix from auth/storage images (#3538)

## [cli@1.32.1] - 2025-09-29

### ⚙️ Miscellaneous Tasks

- *(ci)* Minor improvements to the ci (#3527)
- *(cli)* Update schema (#3529)


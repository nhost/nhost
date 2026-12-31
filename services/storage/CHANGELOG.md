## [storage@0.18.0] - 2026-12-31

### 🚀 Features

- *(dashboard)* Automate documentation screenshot checks (#5516)
- *(storage)* Run storage through the shared service runner (#5502)
- *(engine)* Ship Auth, Storage and Constellation in one engine image (#5614)


### ⚙️ Miscellaneous Tasks

- *(storage)* Fix clamd image build (#5439)
- *(nixos)* Bump nixpkgs and go mod (#5602)

## [storage@0.17.0] - 2026-11-23

### 🚀 Features

- *(storage)* Clean up files after metadata deletion (#5431)

## [storage@0.16.0] - 2026-11-20

### 🚀 Features

- *(storage)* Use pgmigrate to support downing migrations (#5263)


### 🐛 Bug Fixes

- *(storage)* Preserve modification time for transformed images (#5204)
- *(storage)* Skip transforms for conditional image responses (#5205)
- *(storage)* List s3 before hasura when looking for orphans (#5267)
- *(storage)* Preserve original filename when replace metadata omits name (#5271)


### ⚙️ Miscellaneous Tasks

- *(ci)* Update dependencies due to CVEs (#5307)

## [storage@0.15.1] - 2026-09-30

### 🐛 Bug Fixes

- *(docs)* Align specs with reality (#4632)


### ⚙️ Miscellaneous Tasks

- *(nixops)* Bump flake, bump nodejs and tooling (#4894)
- *(nixops)* Bump Go to 1.27 (#4887)
- *(nixops)* Harden validation of the exported Nhost overlay and minor deprecation fixes (#5069)

## [storage@0.15.0] - 2026-06-29

### 🚀 Features

- *(constellation)* Align SQLite LIKE and constraints (#4464)


### 🐛 Bug Fixes

- *(storage)* Authorize file replace before reading request body (#4446)
- *(internal/lib)* Consolidate / improve middleware into shared internal/lib/oapi (#4513)
- *(storage)* Add security response headers to file responses (#4503)
- *(storage)* Bound transform dimensions and blur (#4445)


### ⚙️ Miscellaneous Tasks

- *(nixops)* Drop nix-filter input in favor of pkgs.lib.fileset (#4377)
- *(nixops)* Fix repo after bumping nixpkgs (#4394)
- *(nixops)* Scope pinned toolchain overlays (#4506)
- *(nixops)* Bump oapi-codegen (#4523)

## [storage@0.14.0] - 2026-05-23

### 🚀 Features

- *(cli)* Harden local configserver against cross-origin and exfil access (#4302)


### 🐛 Bug Fixes

- *(ci)* Make build and check work on NixOS (#4234)
- *(storage)* Include file details in batch upload error responses (#4298)
- *(storage)* Paginate S3 listing and correct broken-metadata detection (#4324)


### ⚙️ Miscellaneous Tasks

- *(ci)* Minor changes to go linter to reduce noise (#4329)

## [storage@0.13.0] - 2026-04-17

### 🚀 Features

- *(storage)* Do not require SELECT permissions to upload (#4151)


### 🐛 Bug Fixes

- *(storage)* Forward session headers on /ops/list-broken-metadata (#4131)
- *(storage)* Pass session headers to DeleteFileByID (#4144)


### ⚙️ Miscellaneous Tasks

- *(nixops)* Bump go due to cves (#4124)

## [storage@0.12.1] - 2026-03-18

### 🐛 Bug Fixes

- *(storage)* Do not set CDN-Cache-Control header on public files (#4022)

## [storage@0.12.0] - 2026-03-18

### 🚀 Features

- *(storage)* Allow configuring image processing workers defaulting to 2 * GOMAXPROCS (#4015)
- *(storage)* Added cdn-cache-control middleware (#4003)


### 🐛 Bug Fixes

- *(internal/lib)* Abstract metadata management and allow for fixes/merges (#3953)
- *(storage)* Cleanup multipart form correctly when replacing files (#4002)
- *(storage)* Always detect mimetype when uploading files (#4018)


### ⚙️ Miscellaneous Tasks

- *(storage)* Reflect supported formats for quality option correctly (#4014)

## [storage@0.11.1] - 2026-02-16

### 🐛 Bug Fixes

- *(nixops)* Bump go to 1.26.0 (#3907)
- *(storage)* Memory improvements (#3912)

## [storage@0.11.0] - 2026-02-02

### 🚀 Features

- *(nixops)* Update nixpkgs (#3808)


### 🐛 Bug Fixes

- *(cli)* Bump schema (#3763)
- *(internal/lib)* Avoid reading multipart-form body (#3861)
- *(storage)* Improve image processing and resource management (#3835)

## [storage@0.10.0] - 2025-11-27

### 🚀 Features

- *(storage)* Added support for images/heic (#3694)

## [storage@0.9.1] - 2025-11-06

### 🐛 Bug Fixes

- *(storage)* Format date-time headers with RFC2822 (#3672)

## [storage@0.9.0] - 2025-11-04

### 🚀 Features

- *(internal/lib)* Common oapi middleware for go services (#3663)


### ⚙️ Miscellaneous Tasks

- *(nixops)* Bump go to 1.25.3 and nixpkgs due to CVEs (#3652)

# Changelog

All notable changes to this project will be documented in this file.

## [storage@0.8.2] - 2025-10-14

### ⚙️ Miscellaneous Tasks

- *(auth)* Change some references to deprecated hasura-auth (#3584)
- *(docs)* Udpated README.md and CONTRIBUTING.md (#3587)
- *(storage)* Migrate to urfave and slog libraries (#3606)

## [storage@0.8.1] - 2025-09-30

### 🐛 Bug Fixes

- *(storage)* Pass buildVersion correctly (#3542)

## [storage@0.8.0] - 2025-09-30

## Changes

* feat: generate server boilerplate from openapi schema @dbarrosop (https://github.com/nhost/hasura-storage/pull/245)

## 🧰 Maintenance

* chore: bump nixbuild/nix-quick-install-action from 31 to 32 @[dependabot[bot]](https://github.com/apps/dependabot) (https://github.com/nhost/hasura-storage/pull/244)
* chore: bump nixbuild/nix-quick-install-action from 30 to 31 @[dependabot[bot]](https://github.com/apps/dependabot) (https://github.com/nhost/hasura-storage/pull/242)
* chore: bump Codium-ai/pr-agent from 0.29 to 0.30 @[dependabot[bot]](https://github.com/apps/dependabot) (https://github.com/nhost/hasura-storage/pull/243)

---

For previous versions, please see the [old releases page](https://github.com/nhost/hasura-storage/releases).

## [auth@0.56.0] - 2026-12-31

### 🚀 Features

- *(auth)* Run auth through the shared service runner (#5511)
- *(engine)* Ship Auth, Storage and Constellation in one engine image (#5614)


### 🐛 Bug Fixes

- *(auth)* Copy the parsed path when resolving custom claims (#5660)
- *(auth)* Validate live user state before email deanonymization (#5649)
- *(auth)* Improve email handling and redirect validation (#5638)


### ⚙️ Miscellaneous Tasks

- *(nixos)* Bump nixpkgs and go mod (#5602)

## [auth@0.55.0] - 2026-12-17

### 🚀 Features

- *(auth)* Return state and issuer to OAuth2 consent pages (#5474)
- *(auth)* Let OAuth2 consent pages grant a subset of scopes (#5479)
- *(auth)* Store client IP and user agent in session metadata (#5509)


### 🐛 Bug Fixes

- *(auth)* Limit TOTP attempts per user (#5526)

## [auth@0.54.1] - 2026-12-14

### 🐛 Bug Fixes

- *(auth)* Keep PATs and OAuth2 grants on sign-out-all (#5442)
- *(auth)* Refuse TOTP generation while TOTP is already active (#5525)

## [auth@0.54.0] - 2026-11-27

### 🚀 Features

- *(auth)* Type JWTs by purpose and add audience, sid and jti claims (#5240)


### 🐛 Bug Fixes

- *(auth)* Make ticket redemption single-use under concurrent requests (#5389)
- *(auth)* Keep the MFA ticket when the TOTP code is wrong (#5394)
- *(auth)* Type JWTs by purpose (#5114)


### ⚙️ Miscellaneous Tasks

- *(auth)* Remove pg version from schema dump (#5409)

## [auth@0.53.0] - 2026-11-16

### 🚀 Features

- *(postgres)* Update postgres to 18.6 and drop support for 16 and 17 (#5020)
- *(auth)* ⚠️ **BREAKING** ⚠️ Elevate sessions using TOTP (#4612)
- *(auth)* Use pgmigrate to support downing migrations (#5264)
- *(auth)* ⚠️ **BREAKING** ⚠️ Elevate sessions using email OTP (#4665)
- *(auth)* ⚠️ **BREAKING** ⚠️ Elevate sessions using SMS OTP (#4831)


### 🐛 Bug Fixes

- *(auth)* Don't convert OAuth access errors to internal-server-error (#5058)
- *(auth)* Match email access rules case-insensitively (#5301)
- *(auth)* Prevent panic in parseClaims on empty claim path (#5268)
- *(auth)* Bind webauthn elevation proof to the bearer-token user (#5324)


### ⚙️ Miscellaneous Tasks

- *(auth)* Add generic SMS provider settings to .env.example (#5251)

## [auth@0.52.0] - 2026-09-15

### 🚀 Features

- *(auth)* Added support for generic SMS replacing adhoc implementations (#4314)
- *(auth)* Add SMS deanonymization and phone number changes (#4576)


### 🐛 Bug Fixes

- *(auth)* Prevent mails from threading in gmail (#4622)
- *(auth)* Block IPv6 transition addresses in the CIMD SSRF guard (#4784)
- *(auth)* Guard webauthn challenge storage with a mutex (#4884)
- *(docs)* Align specs with reality (#4632)
- *(auth)* Do not panic when signin/webauthn is called without a body (#4956)


### ⚙️ Miscellaneous Tasks

- *(nixops)* Bump Go to 1.27 (#4887)
- *(docs)* Fix reversed markdown link and typos in docs (#4988)

## [auth@0.51.0] - 2026-07-31

### 🚀 Features

- *(cli)* Embed email templates instead of fetching at runtime (#4273)
- *(cli)* Harden local configserver against cross-origin and exfil access (#4302)
- *(auth)* Add generic upstreamParams passthrough for OAuth2 providers (#4664)


### 🐛 Bug Fixes

- *(ci)* Make build and check work on NixOS (#4234)
- *(auth)* Validate PKCE verifier before consuming authorization code (#4432)
- *(auth)* Prevent JSON injection in turnstile siteverify request (#4431)
- *(internal/lib)* Consolidate / improve middleware into shared internal/lib/oapi (#4513)
- *(auth)* Hash email OTP, make it single-use, and shorten its TTL (#4421)
- *(auth)* ⚠️ **BREAKING** ⚠️ Require elevated permissions to generate TOTP secret (#4493)


### ⚙️ Miscellaneous Tasks

- *(docs)* Fix broken links in auth README (#4292)
- *(ci)* Minor changes to go linter to reduce noise (#4329)
- *(ci)* Follow-up skill improvements (#4332)
- *(nixops)* Drop nix-filter input in favor of pkgs.lib.fileset (#4377)
- *(nixops)* Fix repo after bumping nixpkgs (#4394)
- *(nixops)* Scope pinned toolchain overlays (#4506)
- *(nixops)* Bump oapi-codegen (#4523)

## [auth@0.50.1] - 2026-04-30

### 🐛 Bug Fixes

- *(auth)* Revoke all sessions on password change  (#4192)
- *(auth)* Only invalidate regular refresh tokens (#4226)

## [auth@0.50.0] - 2026-04-20

### 🚀 Features

- *(auth)* Allow disabling auto-signup (#4168)

## [auth@0.49.1] - 2026-04-17

### 🐛 Bug Fixes

- *(auth)* Limit returned rows to the most recent in case users have multiple linked accounts (#4118)
- *(auth)* Strict use of email verified with oauth2 providers (#4162)


### ⚙️ Miscellaneous Tasks

- *(nixops)* Bump go due to cves (#4124)

## [auth@0.49.0] - 2026-03-30

### 🚀 Features

- *(auth)* Allow scoping oauth2 clients by role (#4075)


### 🐛 Bug Fixes

- *(auth)* Select primary verified email from GitHub OAuth (#4085)

## [auth@0.48.0] - 2026-03-28

### 🚀 Features

- *(postgres)* Update versions and extensions (#4034)
- *(auth)* Added pkce (#4038)
- *(auth)* Added support for multiple audiences in idtokens (#3819)


### 🐛 Bug Fixes

- *(internal/lib)* Abstract metadata management and allow for fixes/merges (#3953)
- *(storage)* Handle webauthn verify request correctly (#3983)
- *(auth)* Allow localhost redirects for CIMD client (#4072)


### ⚙️ Miscellaneous Tasks

- *(ci)* Update CLAUDE.md (#3948)

## [auth@0.47.0] - 2026-02-23

### 🚀 Features

- *(auth)* Added graphql scope support to oauth2's userinfo endpoint (#3942)

## [auth@0.46.0] - 2026-02-19

### 🚀 Features

- *(nixops)* Update nixpkgs (#3808)
- *(auth)* Added oauth2/oidc provider functionality (#3922)


### 🐛 Bug Fixes

- *(nixops)* Bump go to 1.26.0 (#3907)

## [auth@0.45.0] - 2026-01-13

### 🚀 Features

- *(auth)* Change locale so it allows for 3 characters (#3776)

## [auth@0.44.2] - 2025-12-18

### 🐛 Bug Fixes

- *(auth)* Add back support for workos connection/organization on signin (#3731)

## [auth@0.44.1] - 2025-12-05

### 🐛 Bug Fixes

- *(auth)* Apply middleware in the correct order (#3741)

## [auth@0.44.0] - 2025-12-04

### 🚀 Features

- *(auth)* Expand turnstile to passwordess and email reset (#3736)

## [auth@0.43.2] - 2025-11-27

### 🐛 Bug Fixes

- *(auth)* Automatic probabilistic cleanup of expired refresh tokens (#3722)

## [auth@0.43.1] - 2025-11-11

### 🐛 Bug Fixes

- *(auth)* Return meaningful error if the provider's account is already linked (#3680)

## [auth@0.43.0] - 2025-11-04

### 🚀 Features

- *(auth)* Encrypt TOTP secret (#3619)
- *(auth)* Added endpoints to retrieve and refresh oauth2 providers' tokens (#3614)
- *(auth)* If the callback state is wrong send back to the redirectTo as provider_state (#3649)
- *(internal/lib)* Common oapi middleware for go services (#3663)


### 🐛 Bug Fixes

- *(auth)* Dont mutate client URL (#3660)


### ⚙️ Miscellaneous Tasks

- *(docs)* Fix broken link in openapi spec and minor mistakes in postmark integration info (#3621)
- *(nixops)* Bump go to 1.25.3 and nixpkgs due to CVEs (#3652)

# Changelog

All notable changes to this project will be documented in this file.

## [auth@0.42.4] - 2025-10-20

### 🐛 Bug Fixes

- *(auth)* Apply relationships on new projects (#3617)

## [auth@0.42.3] - 2025-10-20

### 🐛 Bug Fixes

- *(auth)* Always apply expected metadata (#3616)


### ⚙️ Miscellaneous Tasks

- *(storage)* Migrate to urfave and slog libraries (#3606)

## [auth@0.42.2] - 2025-10-13

### ⚙️ Miscellaneous Tasks

- *(docs)* Udpated README.md and CONTRIBUTING.md (#3587)
- *(auth)* Add wget to docker image (#3601)


For previous versions, please see the [old releases page](https://github.com/nhost/hasura-auth/releases).

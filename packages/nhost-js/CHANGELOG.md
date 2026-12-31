## [@nhost/nhost-js@4.11.1] - 2026-12-31

### Chore

- *(deps)* Update vulnerable dependencies (#5600)
- *(deps)* Update vulnerable dependencies (#5639)
- *(deps)* Update vulnerable dependencies (#5668)

## [@nhost/nhost-js@4.11.0] - 2026-12-21

### 🚀 Features

- *(auth)* Return state and issuer to OAuth2 consent pages (#5474)
- *(auth)* Let OAuth2 consent pages grant a subset of scopes (#5479)


### 🐛 Bug Fixes

- *(auth)* Keep PATs and OAuth2 grants on sign-out-all (#5442)
- *(dashboard)* Upgrade the GraphQL playground to GraphiQL 6 and redesign it (#5446)
- *(nhost-js)* Return the decoded session after a token refresh (#5460)


### ⚙️ Miscellaneous Tasks

- *(nixos)* Bump nixpkgs and go mod (#5602)


### Chore

- *(deps)* Update vulnerable dependencies (#5410)
- *(deps)* Update vulnerable dependencies (#5495)
- *(deps)* Update vulnerable dependencies (#5506)
- *(deps)* Update vulnerable dependencies (#5527)
- *(deps)* Update vulnerable dependencies (#5557)
- *(deps)* Update vulnerable dependencies (#5567)

## [@nhost/nhost-js@4.10.0] - 2026-11-27

### 🚀 Features

- *(auth)* Elevate sessions using TOTP (#4612)
- *(auth)* Elevate sessions using email OTP (#4665)
- *(auth)* Elevate sessions using SMS OTP (#4831)
- *(auth)* Type JWTs by purpose and add audience, sid and jti claims (#5240)


### 🐛 Bug Fixes

- *(nhost-js)* Prevent recursive refresh with custom auth URLs (#5243)
- *(auth)* Type JWTs by purpose (#5114)


### ⚙️ Miscellaneous Tasks

- *(ci)* Update dependencies due to CVEs (#5307)


### Chore

- *(deps)* Update vulnerable dependencies (#5087)
- *(deps)* Update vulnerable dependencies (#5098)
- *(deps)* Update vulnerable dependencies (#5103)
- *(deps)* Update vulnerable dependencies (#5123)
- *(deps)* Update vulnerable dependencies (#5135)
- *(deps)* Update vulnerable dependencies (#5226)
- *(deps)* Update vulnerable dependencies (#5242)
- *(deps)* Update vulnerable dependencies (#5256)
- *(deps)* Fix workspace minimatch, glob and graphql-scalars audits (#5330)
- *(deps)* Update vulnerable dependencies (#5398)

## [@nhost/nhost-js@4.9.0] - 2026-09-30

### 🚀 Features

- *(auth)* Add SMS deanonymization and phone number changes (#4576)


### 🐛 Bug Fixes

- *(codegen)* Emit nullable schemas as `T | null` in the typescript plugin (#4916)
- *(docs)* Correct submodule import in docstring examples (#5002)


### ⚙️ Miscellaneous Tasks

- *(nixops)* Bump Go to 1.27 (#4887)


### Chore

- *(deps)* Update vulnerable dependencies (#4744)
- *(deps)* Update vulnerable dependencies (#4773)
- *(deps)* Update vulnerable dependencies (#4815)
- *(deps)* Update vulnerable dependencies (#4863)
- *(deps)* Update vulnerable dependencies (#4973)
- *(deps)* Update vulnerable dependencies (#4998)

## [@nhost/nhost-js@4.8.0] - 2026-07-31

### 🚀 Features

- *(landing)* Wire into monorepo build & deploy pipeline
- *(landing)* Merge nhost/landing into monorepo (#4688)
- *(auth)* Add generic upstreamParams passthrough for OAuth2 providers (#4664)


### 🐛 Bug Fixes

- *(nhost-js)* Resolve minimatch jest coverage crash (#4626)
- *(ci)* Fix vercel build complaining about a missing functions directory and update deps for vulnerabilities (#4690)

### Chore

- *(deps)* Update vulnerable dependencies (#4610)
- *(deps)* Update vulnerable dependencies (#4726)

## [@nhost/nhost-js@4.7.3] - 2026-06-29

### 🐛 Bug Fixes

- *(deps)* Bump up shellquote due to CVE (#4499)
- *(auth)* Hash email OTP, make it single-use, and shorten its TTL (#4421)
- *(storage)* Bound transform dimensions and blur (#4445)


### ⚙️ Miscellaneous Tasks

- *(nixops)* Scope pinned toolchain overlays (#4506)


### Chore

- *(deps)* Update vulnerable dependencies (#4530)
- *(deps)* Update vulnerable dependencies (#4541)

## [@nhost/nhost-js@4.7.2] - 2026-06-03

### 🐛 Bug Fixes

- *(deps)* Update brace-expansion due to CVE (#4306)
- *(deps)* Fix ws advisory (GHSA-58qx-3vcg-4xpx) (#4307)
- *(nhost-js)* Merge GraphQL request headers (#4437)


### ⚙️ Miscellaneous Tasks

- *(nixops)* Drop nix-filter input in favor of pkgs.lib.fileset (#4377)
- *(nixops)* Migrate cache to r2 (#4393)


### Chore

- *(deps)* Update various packages due to CVEs (#4328)

## [@nhost/nhost-js@4.7.1] - 2026-05-18

### 🐛 Bug Fixes

- *(deps)* Bump up uuid, Astro and xmldom due to CVEs (#4187)
- *(deps)* Fix postcss XSS advisory (GHSA-qx2v-qp2m-jg93) (#4197)
- *(nhost-js)* Rename session.Session to StoredSession to disambiguate from auth.Session (#4194)
- *(auth)* Revoke all sessions on password change  (#4192)
- *(ci)* Make build and check work on NixOS (#4234)
- *(deps)* Fix fast-uri advisory (GHSA-v39h-62p7-jpjc) (#4265)
- *(deps)* Update biome to 2.4.15 (#4270)


### ⚙️ Miscellaneous Tasks

- *(nixops)* Bump nhost cli (#4173)


### Chore

- *(deps)* Update pnpm to v11 (#4275)

## [@nhost/nhost-js@4.7.0] - 2026-04-20

### 🚀 Features

- *(auth)* Allow disabling auto-signup (#4168)


### 🐛 Bug Fixes

- *(deps)* Update lodash due to vulnerability (#4108)
- *(deps)* Update vite due to CVE (#4122)
- *(docs)* Downgrade to vite7 due to incompatibilities (#4134)
- *(nhost-js)* Deduplicate fragment definitions in GraphQL client (#4113)


### ⚙️ Miscellaneous Tasks

- *(ci)* Added a small wrapper around govulncheck to allow filtering some CVEs (#4112)


### Chore

- *(deps)* Update deps due to cve (#4091)

## [@nhost/nhost-js@4.6.0] - 2026-03-28

### 🚀 Features

- *(auth)* Added pkce (#4038)


### 🐛 Bug Fixes

- *(deps)* Upgrade svelte due to vuln (#3935)
- *(deps)* Update rollup and minimatch due to vulnerability (#3959)
- *(deps)* Override tar, svgo and immutable versions to address security audit (#3974)
- *(deps)* Bump up tar version to address security vulnerability audit (#3991)
- *(deps)* Bump up undici to address vulnerability audit (#4004)
- *(deps)* Override various npm packages due to vulns (#4059)


### ⚙️ Miscellaneous Tasks

- *(storage)* Reflect supported formats for quality option correctly (#4014)


### Chore

- *(deps)* Bump devalue due to CVE (#4000)
- *(deps)* Bump go/jsonparser and next due to CVEs (#4019)
- *(deps)* Update various npm packages due to cves (#4073)

## [@nhost/nhost-js@4.5.0] - 2026-02-19

### 🚀 Features

- *(auth)* Added oauth2/oidc provider functionality (#3922)


### 🐛 Bug Fixes

- *(deps)* Bump up markdown-it to address vulnerability (#3914)
- *(deps)* Bump Orval version and remove outdated pnpm overrides (#3920)
- *(deps)* Bump ajv and tar due to cves (#3925)
- *(docs)* Bump minimatch version (#3929)

## [@nhost/nhost-js@4.4.0] - 2026-02-06

### 🚀 Features

- *(ci)* Remove mintlify (#3887)


### 🐛 Bug Fixes

- *(nixops)* Update nodejs to v24 (#3862)
- *(deps)* Update brace-expansion due to cve (#3886)
- *(nhost-js)* Decode base64url-encoded strings correctly in jwt tokens (#3892)

## [@nhost/nhost-js@4.3.0] - 2026-02-02

### 🚀 Features

- *(auth)* Change locale so it allows for 3 characters (#3776)
- *(nixops)* Update nixpkgs (#3808)
- *(nixops)* Package mintlify (#3822)


### 🐛 Bug Fixes

- *(dashboard)* Migrate to biome from prettier in the dashboard (#3788)
- *(examples)* Update svelte and devalue (#3817)
- *(deps)* Added pnpm overrides due to cves (#3831)
- *(deps)* Update nextjs due to vulnerability (#3854)


### ⚙️ Miscellaneous Tasks

- *(nhost-js)* Biome migration follow up (#3812)


### Chore

- *(deps)* Update tar due to cve (#3867)

## [@nhost/nhost-js@4.2.2] - 2026-01-13

### 🐛 Bug Fixes

- *(nhost-js)* Resolve CJS/ESM interop issues for Vite projects (#3784)


### Chore

- *(deps)* Update tar and qs packages (#3786)
- *(deps)* Update react-router (#3790)

## [@nhost/nhost-js@4.2.1] - 2025-12-18

### 🐛 Bug Fixes

- *(auth)* Add back support for workos connection/organization on signin (#3731)


### ⚙️ Miscellaneous Tasks

- *(ci)* Update npm/pnpm and remove deployment token (#3767)

## [@nhost/nhost-js@4.2.0] - 2025-11-27

### 🚀 Features

- *(storage)* Added support for images/heic (#3694)


### 🐛 Bug Fixes

- *(auth)* Return meaningful error if the provider's account is already linked (#3680)
- *(packages/nhost-js)* React native needs special treatment when using FormData (#3697)

## [@nhost/nhost-js@4.1.0] - 2025-11-04

### 🚀 Features

- *(nhost-js)* Added pushChainFunction to functions and graphql clients (#3610)
- *(nhost-js)* Added various middlewares to work with headers and customizable createNhostClient (#3612)
- *(auth)* Added endpoints to retrieve and refresh oauth2 providers' tokens (#3614)


### 🐛 Bug Fixes

- *(dashboard)* Run audit and lint in dashboard (#3578)
- *(nhost-js)* Improvements to Session guard to avoid conflict with ProviderSession (#3662)


### ⚙️ Miscellaneous Tasks

- *(nhost-js)* Generate code from local API definitions (#3583)
- *(docs)* Udpated README.md and CONTRIBUTING.md (#3587)
- *(nhost-js)* Regenerate types (#3648)

# Changelog

All notable changes to this project will be documented in this file.

## [@nhost/nhost-js@4.0.1] - 2025-09-24

### ⚙️ Miscellaneous Tasks

- *(docs)* Update README (#3492)

- fix (packages/nhost-js): force refresh correctly if marginSeconds is set to 0 #54

# 5.0.0-beta.9

- fix (packages/nhost-js): if session doesn't have decodedToken treat as expired #49

# 5.0.0-beta.8

- feat (package/nhost-js): update openapi specs and properly generate formData when uploading/updating files #47
- chore (nhost-js): update openapi #44
- feat (packages/nhost-js): added functions.post method and improve documentation #43
- feat (packages/nhost-js): add decoded token to session storage #37
- feat (packages/nhost-js): graphql.post -> graphql.request #41

# 5.0.0-beta.7

- fix (packages/nhost-js): extract query name from TypedDocumentNode #36

# 5.0.0-beta.6

- fix (packages/nhost-js): added missing endpoints (storage) and baseURL (functions) #35

# 5.0.0-beta.5

- fix (packages/nhost-js): improve some function names, webauthn types and added elevate endpoints #32
- feat (packages/nhost-js): graphl client's post now supports TypedDocumentNode #31
- fix (tools/codegen;packages/nhost-js): encode URL parameters better #30
- fix (packages/next-js): use proper types for Webauthn endpoints #29
- chore (ci): enabled #26

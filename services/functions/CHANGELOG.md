## [functions@2.4.0] - 2026-12-31

### 🚀 Features

- *(ci)* Consolidate and export reusable CI components through Nix (#5220)


### 🐛 Bug Fixes

- *(functions)* Reload dependencies when manifest or lockfile is newly created (#5282)
- *(dashboard)* Upgrade the GraphQL playground to GraphiQL 6 and redesign it (#5446)
- *(functions)* Keep live reload running after a failed build (#5673)


### ⚙️ Miscellaneous Tasks

- *(ci)* Update dependencies due to CVEs (#5307)
- *(nixos)* Bump nixpkgs and go mod (#5602)


### Chore

- *(deps)* Update vulnerable dependencies (#5256)
- *(deps)* Fix workspace minimatch, glob and graphql-scalars audits (#5330)
- *(deps)* Update vulnerable dependencies (#5398)
- *(deps)* Update vulnerable dependencies (#5410)
- *(deps)* Update vulnerable dependencies (#5495)
- *(deps)* Update vulnerable dependencies (#5506)
- *(deps)* Update vulnerable dependencies (#5527)
- *(deps)* Update vulnerable dependencies (#5557)
- *(deps)* Update vulnerable dependencies (#5567)
- *(deps)* Update vulnerable dependencies (#5600)
- *(deps)* Update vulnerable dependencies (#5639)
- *(deps)* Update vulnerable dependencies (#5668)

## [functions@2.3.3] - 2026-10-23

### 🐛 Bug Fixes

- *(functions)* Update node.js to latest versions (#5245)


### ⚙️ Miscellaneous Tasks

- *(functions)* Serve example greetings as plain text to prevent reflected XSS (#5160)


### Chore

- *(deps)* Update vulnerable dependencies (#5087)
- *(deps)* Update vulnerable dependencies (#5098)
- *(deps)* Update vulnerable dependencies (#5103)
- *(deps)* Update vulnerable dependencies (#5123)
- *(deps)* Update vulnerable dependencies (#5135)
- *(deps)* Update vulnerable dependencies (#5226)
- *(deps)* Update vulnerable dependencies (#5242)

## [functions@2.3.2] - 2026-09-30

### 🐛 Bug Fixes

- *(functions)* Pin npm 11 in shared dependency installer (#5014)


### ⚙️ Miscellaneous Tasks

- *(nixops)* Update to nodejs 24.21.0 and pnpm 12 (#5009)


### Chore

- *(deps)* Update vulnerable dependencies (#4998)

## [functions@2.3.1] - 2026-09-16

### 🐛 Bug Fixes

- *(functions)* Add glibc dynamic loader to dev runtime image (#5006)

## [functions@2.2.0] - 2026-07-28

### 🚀 Features

- *(functions)* Remove nodejs 20 support and add nodejs 24 (#4266)
- *(landing)* Wire into monorepo build & deploy pipeline
- *(landing)* Merge nhost/landing into monorepo (#4688)
- *(functions)* Add Node.js 26 runtime support (#4674)


### 🐛 Bug Fixes

- *(ci)* Make build and check work on NixOS (#4234)
- *(deps)* Fix fast-uri advisory (GHSA-v39h-62p7-jpjc) (#4265)
- *(deps)* Update brace-expansion due to CVE (#4306)
- *(deps)* Fix ws advisory (GHSA-58qx-3vcg-4xpx) (#4307)
- *(functions)* Load bundles lazily to fix OOM on large projects (#4230)
- *(deps)* Bump up shellquote due to CVE (#4499)
- *(nhost-js)* Resolve minimatch jest coverage crash (#4626)
- *(ci)* Fix vercel build complaining about a missing functions directory and update deps for vulnerabilities (#4690)
- *(functions)* Populate /etc/passwd et al for node toolchains (#4734)


### 💼 Other

- Merge remote-tracking branch 'origin/main' into feat/merge-landing

# Conflicts:
#	dashboard/pnpm-lock.yaml
#	docs/pnpm-lock.yaml
#	examples/demos/express/pnpm-lock.yaml
#	examples/demos/pnpm-lock.yaml
#	examples/demos/react-demo/pnpm-lock.yaml
#	examples/guides/codegen-nhost/pnpm-lock.yaml
#	examples/guides/pnpm-lock.yaml
#	examples/guides/react-apollo/pnpm-lock.yaml
#	examples/guides/react-query/pnpm-lock.yaml
#	examples/guides/react-urql/pnpm-lock.yaml
#	examples/quickstarts/nextjs/pnpm-lock.yaml
#	examples/quickstarts/react/pnpm-lock.yaml
#	examples/quickstarts/reactnative/pnpm-lock.yaml
#	examples/quickstarts/svelte/pnpm-lock.yaml
#	examples/quickstarts/vue/pnpm-lock.yaml
#	examples/tutorials/nhost-nextjs-tutorial/pnpm-lock.yaml
#	examples/tutorials/nhost-react-tutorial/pnpm-lock.yaml
#	examples/tutorials/nhost-reactnative-tutorial/pnpm-lock.yaml
#	examples/tutorials/nhost-svelte-tutorial/pnpm-lock.yaml
#	examples/tutorials/nhost-vue-tutorial/pnpm-lock.yaml
#	examples/tutorials/pnpm-lock.yaml
#	packages/nhost-js/pnpm-lock.yaml
#	packages/stripe-graphql-js/pnpm-lock.yaml
#	pnpm-lock.yaml
#	pnpm-workspace.yaml
#	services/functions/pnpm-lock.yaml


### ⚙️ Miscellaneous Tasks

- *(ci)* Follow-up skill improvements (#4332)
- *(nixops)* Drop nix-filter input in favor of pkgs.lib.fileset (#4377)
- *(nixops)* Scope pinned toolchain overlays (#4506)


### Chore

- *(deps)* Update pnpm to v11 (#4275)
- *(deps)* Update various packages due to CVEs (#4328)
- *(deps)* Update vulnerable dependencies (#4338)
- *(deps)* Update vulnerable dependencies (#4530)
- *(deps)* Update vulnerable dependencies (#4541)
- *(deps)* Update vulnerable dependencies (#4610)
- *(deps)* Update vulnerable dependencies (#4726)

## [functions@2.1.0] - 2026-04-30

### 🚀 Features

- *(functions)* Reuse esbuild context to lower memory usage (#4211)


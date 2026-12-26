# CI building blocks

Linux jobs use the ephemeral Nhost NixOS fleets defined in the backend's
`infrastructure/docs/github-runners.md`. Labels are
`nhost-<aarch64|x86_64>-<profile>`; both architectures support `1c1g`, `2c2g`,
`2c4g`, `4c8g`, `8c16g`, and `16c32g`. Profiles specify minimum vCPU/RAM
capacity; the fleet can allocate larger instances.

- Metadata, approval, and image-publishing jobs use `nhost-aarch64-1c1g`.
  Changelog tooling, scans, and dependency updates use `nhost-aarch64-2c2g`.
- Standard project builds explicitly select `4c8g` on both Linux architectures.
  Check-only callers use one ARM runner; frontend checks retain x86_64.
- PostgreSQL and Nix cache checks use `nhost-aarch64-16c32g` and
  `nhost-x86_64-8c16g`.
- Vercel callers pass a single full runner label through the required `RUNS_ON`
  input: `nhost-x86_64-4c8g` for Dashboard and `nhost-x86_64-2c4g` for Docs and
  Landing. Unlike the shared check workflow, this input is not a JSON list.
  Browser suites select full labels from their matrix's `runner` field:
  `nhost-x86_64-2c4g` for main/onboarding and `nhost-x86_64-4c8g` for the local
  container stack. Runner labels are used verbatim, not built from size suffixes.
- The documentation screenshot check uses `nhost-x86_64-4c8g` as its reference
  environment. The capture runner starts and removes its own Docker stacks.
- CLI new-project tests stay on x86_64 to consume their x86_64 artifacts.
  CLI `build-multiplatform` also stays on x86_64 to share its cached
  `cli-multiplatform` derivation with `publish-npm` on `ubuntu-latest`.
  CodeQL uses `nhost-x86_64-8c16g`; code review uses `nhost-aarch64-4c8g`.
- No Nhost macOS fleet exists. Native macOS cache warming stays on
  `blacksmith-6vcpu-macos-latest`.
- The two npm trusted-publishing jobs stay on GitHub-hosted `ubuntu-latest`;
  npm rejects self-hosted runner provenance.

Use profile labels alone, not generic `self-hosted` labels. Keep project tools
in pinned Nix shells: these hosts are not Ubuntu, and job containers are
unsupported. Preserve the approval gate and exact approved SHA before running
PR code. The Nhost runner group must allow this repository.

## External issue and PR triage

After adding `external`, `label_external.yaml` dispatches
`gen_nhost_triage.yaml` on `main`. Label events from `GITHUB_TOKEN` do not
start another workflow. The [triage skill](../.github/skills/nhost-triage/SKILL.md)
classifies the report without tools. The workflow checks the live permissions,
label and revision before publishing. It skips bots and internal authors.

- If details are missing, the bot asks the author. A reply can restart triage
  for up to two follow-ups. A maintainer can retry with `/nhost-triage`.
- An Nhost maintainer with write access can comment `/nhost-start` to confirm
  the scope of a pending proposal. Edits to the report, new author replies
  or a new PR head invalidate the decision. A security report goes to the
  private reporting process.
- A small PR gets a review on the recorded commit. A small issue can produce
  a draft under `nhost-triage/issue-<number>`. Check the diff before applying
  `safe_to_test`. Every new commit needs fresh approval, including commits
  from the helper app. No triage action approves CI or merges a PR.

The automatic path covers up to eight files and 250 changed lines. Larger
PRs need confirmation. Changes outside the file and size limits in
`triage.py` stay with a maintainer. A draft can contain only regular source
and documentation files. If a push succeeded but PR creation failed, inspect
the branch and recover the draft manually. A retry never overwrites a branch.

The Nhost Code job uses the cached ARM package in `NHOST_CODE`. Keep the
package pin in sync with a build containing the push skill. The agent runs
in a private filesystem and network namespace. A local bridge forwards
bounded chat requests to one model. Only the publisher can write to GitHub.
It checks the proposed patch in the original index. Full project checks run
after a maintainer approves the commit.

## Shared check/build workflow

`.github/workflows/wf_check.yaml` runs project checks and optionally builds and
uploads artifacts. Project-specific options belong in callers:

```yaml
uses: ./.github/workflows/wf_check.yaml
with:
  RUNS_ON: '["nhost-aarch64-4c8g", "nhost-x86_64-4c8g"]'
  NAME: auth
  PROJECT: services/auth
  GIT_REF: ${{ github.event.pull_request.head.sha || github.sha }}
  BUILD: true
  DOCKER: true
```

Supply the workflow's declared secrets and caller change-detection dependencies.
Secret-bearing `pull_request_target` callers must depend on `check-permissions`
and pass the **approved head SHA**, never a moving PR ref.

- `BUILD` defaults to false; `CHECKS` defaults to true. Release callers set
  `BUILD: true` and `CHECKS: false`.
- `FAIL_FAST` defaults to true. The Nixops check sets it to false so each
  Linux runner can finish warming its cache if the other runner fails.
  To limit memory use, `setup-nix` lets this workflow build two derivations
  at once on ARM64 and one on x86_64, with six cores per derivation.
- `VERSION` defaults to `0.0.0-dev`; `DOCKER` defaults to false.
- `CACHE_TARGET` defaults to `.#packages.{system}.nixops`; `{system}` expands to
  the native Nix system. Receivers can select another cached installable, such
  as `.#devShells.{system}.cache`. Bootstrap/refresh callers that build and upload
  the target set `SKIP_CACHE_CHECK: true` to bypass the ready-cache gate.
- `LOGIN_ECR` defaults to false; enable it for authenticated ECR access during
  integration checks.
- Every caller in this repository explicitly sets `RUNS_ON`, a JSON runner-label
  list. The shared interface retains the default
  `["nhost-aarch64-4c8g", "nhost-x86_64-4c8g"]` for external consumers.
  Each entry creates one matrix job and is used verbatim as its runner label;
  checks run only on the first entry. Check-only callers pass one runner, for
  example `RUNS_ON: '["nhost-aarch64-4c8g"]'`. Larger workloads pass
  larger labels; macOS warming passes
  `RUNS_ON: '["blacksmith-6vcpu-macos-latest"]'`.
  Artifact platforms come from the actual host. Select only one runner per
  OS/architecture so artifact names remain unique.
- `ENV` is a newline-separated list of environment assignments.
  `ARTIFACT_SUFFIX` distinguishes Node/Postgres variants. Functions run integration
  checks only on Node 22; PostgreSQL checks both majors.
- Artifact names are `<name>-artifact<suffix>-<os>-<arch>-<version>` and
  `<name>-docker-image<suffix>-<os>-<arch>-<version>`, with 7-day retention.

The checks leg records check/dev-shell derivations and dry-runs the check.
Unless the check is cached, it runs `make dev-env-up` followed by `make check`,
including project `_check-pre` hooks and `NIX_CHECK_EXTRA_ARGS`. Any failure
stops version stamping and artifact builds; the cache step still runs.

Artifact builds then stamp version metadata, record artifact derivations, build,
and upload. `0.0.0-dev` builds skip stamping so integration outputs can be reused.
Image packaging sets `LOAD_DOCKER_IMAGE=false`; only integration setup loads
images into Docker. Build-only callers skip the check phase. Separate
`result-bin`, `result-image`, `result-dev-env`, and `result-check` links retain
each phase's output.

Image publishers download only matching image artifacts. The ECR publisher runs
on `nhost-aarch64-1c1g` and accepts `ARCHS` (default `["x86_64", "aarch64"]`), optional
`GIT_REF`, and `AWS_REGION` (default `eu-central-1`). Single-architecture
publishing is supported.

## Nix cache

`.github/actions/setup-nix` initializes `NIX_CACHE_ROOTS` with locked flake
inputs, excluding this repository's per-commit source. It verifies that `CACHE_TARGET`
needs no local build, except for `NAME: nixops` or `SKIP_CACHE_CHECK: "true"`
(the string form for direct action callers).

Record derivations **before** executing them:

```sh
make --no-print-directory cache-check-roots >> "$NIX_CACHE_ROOTS"
make --no-print-directory cache-build-roots >> "$NIX_CACHE_ROOTS"
make --no-print-directory cache-image-roots >> "$NIX_CACHE_ROOTS"
```

Use the check roots before probing development checks, and artifact roots after
checks and version stamping. Custom builds append `nix path-info --derivation`
results with the same environment and impurity flags as the build. Docker Make
targets also record auxiliary image graphs during integration setup.

`.github/actions/cache-nix` takes `ROOTS_FILE: ${{ env.NIX_CACHE_ROOTS }}`. It
uploads realized outputs reachable from those graphs, including successful intermediates
of failed checks, runtime references, and locked inputs. It does not scan the
whole store or upload incidental evaluation sources or `.drv` files. Only
unsigned paths or paths signed exclusively by the Nhost key are probed and
uploaded; paths with upstream signatures are neither probed nor mirrored.
Missing paths are probed in parallel before signing/uploading. Paths signed
only by Nhost are retried if an earlier upload did not publish them.

Probe, authentication, signing, and upload errors fail the cache action.
This fails `wf_check`; cache steps after publication in `wf_release_npm.yaml`
and `cli_wf_release.yaml` use `continue-on-error: true` so cache errors do not
fail published releases.

### Hosts with preinstalled Nix

On these hosts, `cachix/install-nix-action` skips `extra_nix_config`.
`setup-nix` writes the daemon's default and `nhost-nix-cache` AWS profiles and
restarts it, but does not write `nix.conf`. The host must enable `nix-command`
and `flakes`, `fallback = true`, and `sandbox = relaxed`, and configure the R2
substituter and `NIX_CACHE_PUB_KEY` alongside `cache.nixos.org` and its key.
A trusted runner user with `accept-flake-config = true` can use the flake's
sandbox and substituter settings instead.

Provide a GitHub `access-tokens` entry readable by the runner's Nix clients.
Use a token with no repository or organization permissions, only to raise public
fetch rate limits. Keep it outside the world-readable Nix store (for example,
in an included file, not `nix.settings`) and never print it.

Custom hosts must also provide tools used directly by their jobs: `jq`, AWS CLI,
`zstd`, `zip`/`unzip`, Skopeo, Docker with Compose, `gh`, GNU make, git, OpenSSL,
awk, passwordless sudo, and standard bash/GNU utilities including `grep -P`.
`setup-nix` does not install these tools.

## Synchronizing shared CI files

`packages.<system>.ci-files` bundles the shared check/ECR workflows, setup/cache
actions, general/release Makefiles, and portable tests verbatim. `bundle.json`
records the repository, Git revision, and SHA-256 hashes; payloads live under
`files/` at their source paths. `apps.<system>.sync-ci` installs selected exports
without running Git commands, staging, committing, or pushing.

The receiving checkout owns `build/shared-ci.json`. Install these exports
together for the shared check workflow and ECR publisher:

```json
{
  "repository": "nhost/nhost",
  "files": [
    {
      "source": ".github/workflows/wf_check.yaml",
      "path": ".github/workflows/wf_check.yaml"
    },
    {
      "source": ".github/workflows/wf_docker_push_image_ecr.yaml",
      "path": ".github/workflows/wf_docker_push_image_ecr.yaml"
    },
    {
      "source": ".github/actions/setup-nix/action.yml",
      "path": ".github/actions/setup-nix/action.yml"
    },
    {
      "source": ".github/actions/cache-nix/action.yml",
      "path": ".github/actions/cache-nix/action.yml"
    },
    {
      "source": ".github/actions/cache-nix/cache.sh",
      "path": ".github/actions/cache-nix/cache.sh"
    },
    {
      "source": ".github/actions/cache-nix/test_cache.py",
      "path": ".github/actions/cache-nix/test_cache.py"
    },
    {
      "source": "build/makefiles/general.makefile",
      "path": "build/makefiles/general.makefile"
    },
    {
      "source": "build/makefiles/release.makefile",
      "path": "build/makefiles/release.makefile"
    },
    {
      "source": "ci/tests/test_workflows.py",
      "path": "nix/tests/test_workflows.py"
    },
    {
      "source": "ci/tests/test_shared_ci.py",
      "path": "nix/tests/test_shared_ci.py"
    }
  ]
}
```

Keep non-test exports at their source paths: workflows call fixed action paths,
`cache.sh` and its test are siblings, and `general.makefile` includes
`release.makefile`. The two `ci/tests` exports may move together to a directory
exactly two levels below the receiver root, such as `nix/tests` above.
`sync-ci` copies manifest entries only; it does not enforce these installation
constraints or implicitly install new exports.

Pin updates to a published commit; `--target` defaults to the current directory:

```sh
nix run github:nhost/nhost/<commit>#sync-ci -- --target /path/to/checkout --dry-run
nix run github:nhost/nhost/<commit>#sync-ci -- --target /path/to/checkout
nix run github:nhost/nhost/<commit>#sync-ci -- --target /path/to/checkout --check
```

Absent destinations need no recorded hash. Existing files must match their
recorded hash/executable flag or already match the desired bundle. Hash-only
manifests are supported; synchronization adds executable flags. Local
modifications, unexported sources, duplicate/overlapping paths, symlinks,
path traversal, and destinations inside `.git` are rejected before writes.
Unmapped wrappers and callers are untouched.

The app sets the manifest's `revision`, `status`, hashes, and executable flags;
other metadata is preserved. Replacements are atomic per file, with the manifest
written last. Rerun interrupted copies safely; do not concurrently edit managed
files. Review the diff and run receiver checks before committing: synchronization
does not adapt callers to interface changes. When updating older callers,
replace `ARCHS`, `RUNNER`, `RUNNER_SIZE` and `CHECK_RUNNER_SIZE` with a `RUNS_ON`
runner-label list. `--check` returns 0 when current, 1 when updates are needed,
and 2 for invalid/unsafe inputs. `--dry-run` never writes.

Apply/check requires a clean Git-backed source with an exact revision. Dirty
and `path:` sources support previews only:

```sh
nix run path:.#sync-ci -- --target /path/to/checkout --dry-run
```

Run the portable tests from the receiver root (`test_cache.py` uses the current
directory):

```sh
python3 .github/actions/cache-nix/test_cache.py
python3 -m unittest discover -s nix/tests -p 'test_*.py'
```

They require Python with PyYAML, bash, GNU make/sed/grep/coreutils, findutils, jq,
and zip, as supplied by `checks.<system>.ci`.

## Validation

```sh
system=$(nix eval --impure --raw --expr builtins.currentSystem)
nix build "path:.#checks.$system.ci" --no-link --print-build-logs
nix build "path:.#checks.$system.nixops" --no-link --print-build-logs
```

`path:` includes untracked files. The CI check supplies PyYAML, Pillow,
diffutils, and the `CI_FILES`/`SYNC_CI` fixtures. A bare host Python
invocation may lack those dependencies.
It is also part of the nixops check. `ci/`-only changes trigger nixops checks
without changing the shared `packages.<system>.nixops` toolchain cache gate.
Tests run offline with mocked Nix/AWS/Docker interfaces; they do not exercise
runner availability, OIDC, registry access, or platform integration tests.

For targeted runs of `ci/tests`, use a Nix Python interpreter built with
PyYAML and Pillow, and put `cmp` from diffutils on `PATH`. Adding a Python
package to `nix shell` on its own does not extend the interpreter's import
path.

When verifying cached derivation handoffs with `nix derivation show`, Nix 2.34
wraps results in `derivations` and uses store basenames in `inputs.drvs`.
Older output formats use full store paths in `inputDrvs`.

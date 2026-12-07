#!/usr/bin/env bash
set -euo pipefail

root=$(git -C "$(dirname "${BASH_SOURCE[0]}")" rev-parse --show-toplevel)
scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT
context="$scratch/context"
exported="$scratch/exported"
engine=services/engine
mkdir "$context"

# Use committed inputs and the candidate ignore file, never local worktree data.
git -C "$root" archive HEAD | tar -xf - -C "$context"
cp "$root/$engine/Dockerfile.dockerignore" "$context/$engine/Dockerfile.dockerignore"
cat > "$context/$engine/Dockerfile" <<'DOCKERFILE'
FROM scratch
COPY . /
DOCKERFILE

excluded=(
    services/auth/.secrets
    services/storage/.env.local
    services/constellation/integration/.nhost/data/pgfile
    services/constellation/.nhost/engine_context_dev.go
    services/storage/build/engine_context_dev.go
    services/storage/image/testdata/engine_context_fixture.go
    services/engine/engine_context_test.go
)
for path in "${excluded[@]}"; do
    mkdir -p "$context/$(dirname "$path")"
    case "$path" in
        *.go) printf 'package main\n' ;;
        *) printf 'synthetic context fixture\n' ;;
    esac > "$context/$path"
done
ln -s missing "$context/services/engine/result"
excluded+=(services/engine/result)

dotfile=services/auth/email-templates/en/.engine-context-fixture
printf 'synthetic embedded dotfile\n' > "$context/$dotfile"

cd "$context"
docker buildx build --file "$engine/Dockerfile" --output "type=local,dest=$exported" .

failed=0
for path in "${excluded[@]}"; do
    if [[ -e "$exported/$path" || -L "$exported/$path" ]]; then
        printf 'Unexpected Docker context input: %s\n' "$path" >&2
        failed=1
    fi
done
(( failed == 0 )) || exit 1

for path in go.mod go.sum vendor/modules.txt; do
    if [[ ! -f "$exported/$path" ]]; then
        printf 'Missing Docker context input: %s\n' "$path" >&2
        exit 1
    fi
done

# Use the Dockerfile's Go toolchain and build settings, without needing vips-dev:
# Compare the selected source files, dependencies, and embeds without compiling cgo.
builder=$(awk '$1 == "FROM" && $4 == "build" { print $2; exit }' "$root/$engine/Dockerfile")
manifest() {
    local format='{{.ImportPath}}{{range .GoFiles}}{{printf "\n  go %s" .}}{{end}}'
    format+='{{range .CgoFiles}}{{printf "\n  cgo %s" .}}{{end}}{{range .CFiles}}{{printf "\n  c %s" .}}{{end}}'
    format+='{{range .EmbedPatterns}}{{printf "\n  pattern %s" .}}{{end}}{{range .EmbedFiles}}{{printf "\n  file %s" .}}{{end}}'
    docker run --rm --network none --mount "type=bind,src=$1,dst=/src,readonly" --workdir /src \
        --env CGO_ENABLED=1 --env GOEXPERIMENT=jsonv2 "$builder" \
        go list -mod=vendor -deps -f "$format" "./$engine"
}
manifest "$context" > "$scratch/full.manifest"
if ! grep -Fxq "  file ${dotfile#services/auth/email-templates/}" "$scratch/full.manifest"; then
    printf 'Go did not embed the Auth dotfile fixture: %s\n' "$dotfile" >&2
    exit 1
fi
manifest "$exported" > "$scratch/exported.manifest"
diff -u "$scratch/full.manifest" "$scratch/exported.manifest"
printf 'Docker context exclusions, build dependencies and embedded inputs verified.\n'

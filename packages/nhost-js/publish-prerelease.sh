#!/usr/bin/env bash

set -euo pipefail

usage() {
    printf 'Usage: %s [ai-sdk|next]\n' "${0##*/}"
    printf 'Publish a public npm prerelease. Defaults to ai-sdk; next moves the existing next tag.\n'
}

fail() {
    printf '%s\n' "$1" >&2
    exit 1
}

if [[ $# == 1 && $1 == --help ]]; then
    usage
    exit 0
fi

tag=${1-ai-sdk}
if [[ $# -gt 1 || ($tag != ai-sdk && $tag != next) ]]; then
    usage >&2
    exit 1
fi
[[ -t 0 ]] || fail 'Run this script from an interactive terminal.'

cd -- "$(dirname -- "${BASH_SOURCE[0]}")"
package=@nhost/nhost-js
registry=https://registry.npmjs.org/

# Exclude the release helper itself so it can run before it is committed.
status=$(git status --porcelain -- :/ ':(top,exclude)packages/nhost-js/publish-prerelease.sh')
[[ -z $status ]] || fail 'Commit or stash your changes before publishing from HEAD.'
commit=$(git rev-parse HEAD)

scope_registry=$(pnpm config get @nhost:registry)
[[ $scope_registry == undefined || ${scope_registry%/} == "${registry%/}" ]] ||
    fail 'The @nhost scope is configured to use a different npm registry.'
tags=$(pnpm view "$package" dist-tags --json --registry="$registry")
latest=$(node -p 'JSON.parse(process.argv[1]).latest' "$tags")
[[ $latest =~ ^([0-9]+)\.([0-9]+)\.([0-9]+)$ ]] || fail "Expected a stable latest version, got: $latest"
# The fixed-width timestamp sorts by time, and the t prefix sorts after older g<hash> builds.
version="${BASH_REMATCH[1]}.${BASH_REMATCH[2]}.$((BASH_REMATCH[3] + 1))-$tag.t$(date -u +%Y%m%d%H%M%S).g${commit:0:10}"

pnpm build
stage=$(mktemp -d)
trap 'rm -rf -- "$stage"' EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
tarball="$stage/nhost-js-$version.tgz"
(
    cp -p -- package.json "$stage/package.json"
    trap 'mv -f -- "$stage/package.json" package.json' EXIT
    pnpm version "$version" --no-git-tag-version --no-git-checks
    pnpm pack --out "$tarball"
)

printf '\nCurrent npm tags:\n%s\n\nPackage: %s@%s\nCommit:  %s\nTag:     %s\n' "$tags" "$package" "$version" "$commit" "$tag"
if ! read -r -p "Type 'yes' to publish publicly to npmjs.org: " answer || [[ $answer != yes ]]; then
    printf 'Not published.\n'
    exit 0
fi

pnpm publish "$tarball" --tag "$tag" --registry="$registry" --access public --no-git-checks
printf 'Install with: pnpm add %s@%s\n' "$package" "$tag"

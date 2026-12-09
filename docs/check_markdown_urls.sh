#!/usr/bin/env bash

# Checks the Markdown version of each docs page (src/pages/[...slug].md.ts) in
# a finished build: every page has one, links it from <head>, and it holds the
# rendered page rather than MDX source.

set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")"

out=dist/client
errors=0

fail() {
  echo "❌ $*"
  errors=$((errors + 1))
}

pages=$(find src/content/docs -name '*.md' -o -name '*.mdx' | wc -l | tr -d ' ')
# install-mcp.md is a hand-written file from public/, not a docs page.
markdown_files=$(find "$out" -name '*.md' ! -path "$out/install-mcp.md" | wc -l | tr -d ' ')
if [[ "$markdown_files" -ne "$pages" ]]; then
  fail "$pages docs pages but $markdown_files Markdown files in $out"
fi

linked=0
while IFS= read -r html; do
  href=$(grep -o '<link rel="alternate" type="text/markdown" href="[^"]*"' "$html" |
    sed 's/.*href="\([^"]*\)"/\1/' || true)
  [[ -z "$href" ]] && continue
  linked=$((linked + 1))
  file="$out$href"
  if [[ ! -f "$file" ]]; then
    fail "$html links $href, which was not built"
  elif ! head -n 1 "$file" | grep -q '^# '; then
    fail "$href does not start with the page title"
  fi
done < <(find "$out" -name '*.html')

if [[ "$linked" -ne "$pages" ]]; then
  fail "$pages docs pages but $linked HTML pages link a Markdown version"
fi

if grep -rlE "from '(@components|@astrojs/starlight/components)'" --include='*.md' "$out"; then
  fail "the files above contain MDX imports instead of rendered content"
fi

if [[ "$errors" -gt 0 ]]; then
  exit 1
fi

echo "✅ $pages docs pages have a Markdown version."

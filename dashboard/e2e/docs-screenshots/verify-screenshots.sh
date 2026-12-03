#!/usr/bin/env bash
set -euo pipefail

baseline_dir="$1"
generated_dir="$2"
report_dir="$3"
shift 3

png_comparator="$(dirname "${BASH_SOURCE[0]}")/compare-pngs.py"
status=0
declare -A expected=()
for file in "$@"; do
    expected["$file"]=1
    baseline="$baseline_dir/$file"
    generated="$generated_dir/$file"
    if [[ ! -s "$generated" ]]; then
        echo "Missing capture: $file" >&2
    elif [[ ! -s "$baseline" ]]; then
        echo "Missing baseline: $file" >&2
    elif cmp -s "$baseline" "$generated" || python3 "$png_comparator" "$baseline" "$generated"; then
        continue
    else
        echo "Changed screenshot: $file" >&2
    fi
    status=1
    if [[ -s "$baseline" ]]; then
        mkdir -p "$(dirname "$report_dir/expected/$file")"
        cp "$baseline" "$report_dir/expected/$file"
    fi
    if [[ -s "$generated" ]]; then
        mkdir -p "$(dirname "$report_dir/actual/$file")"
        cp "$generated" "$report_dir/actual/$file"
    fi
done

while IFS= read -r -d '' generated; do
    file="${generated#"$generated_dir/"}"
    if [[ ! -v 'expected[$file]' ]]; then
        echo "Unexpected capture: $file" >&2
        mkdir -p "$(dirname "$report_dir/actual/$file")"
        cp "$generated" "$report_dir/actual/$file"
        status=1
    fi
done < <(find "$generated_dir" -type f -name '*.png' -print0 | LC_ALL=C sort -z)

if (( status == 0 )); then
    echo "Verified $# screenshots against docs/public/images/"
else
    echo "Screenshot differences saved to $report_dir" >&2
fi
exit "$status"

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
    details=""
    if [[ ! -s "$generated" ]]; then
        problem="Missing capture"
    elif [[ ! -s "$baseline" ]]; then
        problem="Missing baseline"
    elif cmp -s "$baseline" "$generated"; then
        continue
    elif details=$(python3 "$png_comparator" "$baseline" "$generated" "$report_dir/diff/$file"); then
        if [[ -n "$details" ]]; then
            echo "Matched screenshot: $file ($details)"
        fi
        continue
    elif (( $? == 1 )); then
        problem="Changed screenshot"
    else
        problem="Comparison failed"
    fi
    echo "$problem: $file${details:+ ($details)}" >&2
    if [[ -n "${GITHUB_STEP_SUMMARY:-}" ]]; then
        if (( status == 0 )); then
            printf '\n| Screenshot | Problem | Details |\n| --- | --- | --- |\n' >> "$GITHUB_STEP_SUMMARY"
        fi
        printf '| %s | %s | %s |\n' "$file" "$problem" "$details" >> "$GITHUB_STEP_SUMMARY"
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

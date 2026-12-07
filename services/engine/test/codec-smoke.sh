#!/usr/bin/env bash
set -euo pipefail

if (( $# != 1 )); then
    printf 'Usage: %s <engine-image>\n' "$0" >&2
    exit 2
fi
root=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../../.." && pwd)
fixture="$root/services/storage/image/testdata/nhost.jpg"

docker run --rm -i --entrypoint /bin/sh --env CODEC_APK_REPOSITORY \
    --mount "type=bind,src=$fixture,dst=/input.jpg,readonly" "$1" -eu <<'SH'
work=$(mktemp -d)
# Extract only the CLI tools. Do not install or upgrade any runtime libraries or plugins.
# CODEC_APK_REPOSITORY can point to an alternate Alpine community mirror.
set --
if [ -n "${CODEC_APK_REPOSITORY:-}" ]; then
    set -- --repositories-file /dev/null --repository "$CODEC_APK_REPOSITORY"
fi
timeout 60 apk --no-cache --timeout 15 "$@" fetch -o "$work" vips-tools
apk extract --destination "$work" --no-chown "$work"/vips-tools-*.apk
PATH="$work/usr/bin:$PATH"

check_codec() {
    format=$1 loader=$2 offset=$3 magic=$4
    output="$work/out.$format"
    decoded="$work/decoded.v"
    if ! vips copy /input.jpg "$output"; then
        printf 'Failed to encode %s\n' "$format" >&2
        return 1
    fi
    actual_loader=$(vipsheader -f vips-loader "$output") || return 1
    actual_magic=$(od -An -v -tx1 -j "$offset" -N "$((${#magic} / 2))" "$output" | tr -d ' \n')
    if [ "$actual_loader" != "$loader" ] || [ "$actual_magic" != "$magic" ]; then
        printf 'Unexpected %s loader or signature: %s %s\n' "$format" "$actual_loader" "$actual_magic" >&2
        return 1
    fi
    # Writing a native VIPS raster forces a pixel decode, unlike vipsheader alone.
    vips copy "$output" "$decoded" || return 1
    width=$(vipsheader -f width "$decoded") || return 1
    height=$(vipsheader -f height "$decoded") || return 1
    if [ "$width" != 678 ] || [ "$height" != 258 ]; then
        printf 'Unexpected %s dimensions: %sx%s\n' "$format" "$width" "$height" >&2
        return 1
    fi
    printf '%s encoded and decoded (%sx%s)\n' "$format" "$width" "$height"
}

status=0
# JPEG SOI, WebP RIFF form type, and the two ISO BMFF major brands.
check_codec jpg jpegload 0 ffd8ff || status=1
check_codec webp webpload 8 57454250 || status=1
check_codec avif heifload 4 6674797061766966 || status=1
check_codec heic heifload 4 6674797068656963 || status=1
exit "$status"
SH

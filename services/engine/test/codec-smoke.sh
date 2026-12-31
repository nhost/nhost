#!/usr/bin/env bash
set -euo pipefail

image=${1:?usage: codec-smoke.sh IMAGE}
fixture=$(dirname "$0")/../../storage/image/testdata/nhost.jpg
templates=$(dirname "$0")/../../auth/email-templates
work=$(mktemp -d)
name=engine-codec-smoke-${work##*/}
# Files copied out of the image keep their read-only store modes.
trap 'if [[ -d $work/email-templates ]]; then chmod -R u+w "$work/email-templates"; fi; rm -rf "$work"' EXIT

fail() {
  echo "codec smoke: $*" >&2
  exit 1
}

config=$(docker image inspect --format '{{.Config.User}} {{json .Config.Entrypoint}} {{json .Config.Cmd}}' "$image")
[[ $config == '65532:65532 ["/bin/nhost-engine"] ["serve"]' ]] || fail "unexpected image config: $config"

# Auth falls back to English-only embedded templates without this tree.
container=$(docker create "$image")
status=0
docker cp -q "$container:/share/email-templates" - | tar -x -C "$work" || status=$?
docker rm "$container" >/dev/null
[[ $status == 0 ]] || fail "missing /share/email-templates"
diff -r "$templates" "$work/email-templates" || fail "packaged Auth email templates differ"

run() {
  docker run --rm --name "$name" --network none "${options[@]}" "$@"
}

options=()
run "$image" --version
# No database or listener here. GNU wget must reach the connection attempt
# (exit 4); the live integration suite checks the successful response.
status=0
run --entrypoint wget "$image" -q -O /dev/null http://127.0.0.1:8000/auth/healthz || status=$?
[[ $status == 4 ]] || fail "unexpected wget exit status: $status"

for user in default 12345:12345; do
  # Only the bind mount inside the private temp directory is world-writable.
  dir=$work/$user
  mkdir -m 0777 "$dir"
  install -m 0644 "$fixture" "$dir/input.jpg"
  options=(--mount "type=bind,src=$dir,dst=/work")
  if [[ $user != default ]]; then
    options+=(--user "$user")
  fi
  run --entrypoint vips "$image" copy /work/input.jpg /tmp/test.v

  for format in jpg webp avif heic; do
    echo "Testing $format as $user"
    run --entrypoint vips "$image" copy /work/input.jpg "/work/$format.$format"
    magic=$(od -An -tx1 -N12 "$dir/$format.$format" | tr -d ' \n')
    # JPEG SOI, RIFF...WEBP, or an ISO BMFF ftyp box with the expected brand.
    case $format:$magic in
      jpg:ffd8ff*) ;;
      webp:52494646????????57454250) ;;
      avif:????????6674797061766966) ;;
      heic:????????6674797068656963) ;;
      *) fail "unexpected $format signature: $magic" ;;
    esac

    # Force a full pixel decode before checking the native raster dimensions.
    run --entrypoint vips "$image" copy "/work/$format.$format" "/work/$format.v"
    header=$(run --entrypoint vipsheader "$image" "/work/$format.v")
    [[ $header == *': 678x258 '* ]] || fail "unexpected raster: $header"
  done
done

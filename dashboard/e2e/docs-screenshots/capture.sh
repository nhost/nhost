#!/usr/bin/env bash
set -euo pipefail

usage() {
    echo "Usage: $0 {quickstarts|tutorials|guides|antivirus|all} [--check]" >&2
    echo "       $0 from-ci RUN_ID" >&2
    exit 2
}

[[ $# -ge 1 && $# -le 2 ]] || usage
mode="${2:-}"
if [[ "$1" == from-ci ]]; then
    [[ "$mode" =~ ^[0-9]+$ ]] || usage
else
    [[ -z "$mode" || "$mode" == --check ]] || usage
fi

capture_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
dashboard_dir="$(cd "$capture_dir/../.." && pwd)"

baseline_dir="$dashboard_dir/../docs/public/images"
sections=(quickstarts tutorials guides)

if [[ "$mode" == --check && -z "${DOCS_SCREENSHOT_REPORT_DIR:-}" ]]; then
    mkdir -p "$dashboard_dir/test-results"
    DOCS_SCREENSHOT_REPORT_DIR="$(mktemp -d "$dashboard_dir/test-results/docs-screenshot-check.XXXXXXXX")"
fi

if [[ "$1" == all ]]; then
    args=()
    if [[ "$mode" == --check ]]; then
        args+=(--check)
    fi
    status=0
    for section in "${sections[@]}"; do
        section_status=0
        DOCS_SCREENSHOT_REPORT_DIR="${DOCS_SCREENSHOT_REPORT_DIR:-}" \
            bash "$capture_dir/capture.sh" "$section" "${args[@]}" || section_status=$?
        case "$section_status" in
            0) ;;
            130|143) exit "$section_status" ;;
            *) status=1 ;;
        esac
    done
    exit "$status"
fi

if ! python3 -c 'import sys; from PIL import features; sys.exit(not features.check("webp"))'; then
    echo "Run the capture inside nix develop .#dashboard-docs-screenshots for Pillow with WebP support." >&2
    exit 1
fi

select_suite() {
    local antivirus_images=(storage/av_{03,04,05,06}.png)
    with_clamav=false
    case "${1:-}" in
        quickstarts)
            filters=(getting-started/quickstart/)
            files=(quickstarts/react/{sql-editor,permissions}.png)
            ;;
        tutorials)
            filters=(getting-started/tutorials/)
            files=(tutorials/todos/{1,2,3,4,5}.png tutorials/uploads/{1,2,3,4}.png)
            ;;
        antivirus)
            with_clamav=true
            filters=('products/storage/antivirus\.capture\.ts$')
            files=("${antivirus_images[@]}")
            ;;
        guides)
            with_clamav=true
            filters=(getting-started/local-development/ platform/cli/ products/)
            files=(
                cli/{local-dashboard,create-table-messages,matrix-permissions,insert-permissions}.png
                products/database/dashboard-database.png
                graphql/dashboard-permissions.png
                storage/permissions_grid.png
                graphql/rule-editor-{simple,add,groups,relationship}.png
                graphql/computed-fields-{section,new,function-preview,row-actions,session-argument,communities}.png
                storage/{suggested-relationships,uploaded-by-user-relationship}.png
                storage/permissions-communities-select.png
                storage/permissions-community_members-{select,insert,delete}.png
                storage/permissions-community_files-{select,insert,delete}.png
                storage/permissions-storage_files-{upload,download,delete}.png
                events/cron-trigger-{create,overview,events}.png
                events/event-trigger-{create,overview,invoke,events,invocation-details}.png
                events/scheduled-event-{create,list,invocation-details}.png
                events/{retry-configuration,additional-headers,transformations-request-options,transformations-payload,transformations-slack-example}.png
                products/graphql/actions/{new-action,action-definition,type-configuration,handler-and-options,header-settings,viewing-an-action,custom-types-editor}.png
                products/graphql/actions/{request-and-response-options,payload-transform,response-transform,edit-relationships,create-relationship}.png
                products/graphql/permissions/examples/actions-{section,edit-permissions,permissions-table}.png
                graphql/remote-schemas-{create,customizations}.png
                graphql/remote-schemas-{settings-permissions,permissions-edit,permissions-cell,permissions-roles,permissions-preset-dropdown}.png
                products/database/native-queries/{native-queries-nav,logical-models-new,logical-models-create,native-queries-new,native-queries-create,permissions-nav,permissions-select,permissions-save}.png
                products/database/native-queries/{graphql-playground-nav,graphql-playground-query,relationships-nav,relationships-create,graphql-playground-query-nested-field,logical-models-delete}.png
                products/auth/oauth2/{settings,dashboard-create-oauth2-client,permissions-insert,permissions-select,permissions-update,permissions-delete}.png
                products/ai/mcp/authentication/{oauth2-provider,oauth2-provider-configs,cimd}.png
                auth/jwt/{symmetric,asymmetric,external}.png
                auth/sign-in-otp.png
                products/auth/otp/sms/phone-number.png
                auth/elevated-permissions/{select,update}.png
                auth/provider-connect-permissions.png
                ai/enabling/{database,settings}.png
                ai/auto-embeddings/{table,column,outdated}.png
                "${antivirus_images[@]}"
            )
            ;;
        *) usage ;;
    esac
}

if [[ "$1" == from-ci ]]; then
    work_dir="$(mktemp -d)"
    trap 'rm -rf "$work_dir"' EXIT
    gh run download "$2" --name dashboard-doc-screenshot-differences --dir "$work_dir/report"
    if compgen -G "$work_dir/report/*/traces/*/trace.zip" >/dev/null; then
        echo "Run $2 contains Playwright failure traces. Fix the tests and rerun CI first." >&2
        exit 1
    fi

    # CI reports only differences. Trust the local suite lists, not paths from the artifact.
    updates=()
    for section in "${sections[@]}"; do
        select_suite "$section"
        for file in "${files[@]}"; do
            actual="$work_dir/report/$section/actual/$file"
            [[ -f "$actual" ]] || continue
            mkdir -p "$work_dir/captures/$(dirname "$file")"
            mv "$actual" "$work_dir/captures/$file"
            updates+=("$file")
        done
    done
    if (( ${#updates[@]} == 0 )); then
        echo "No registered screenshots found in the actual/ directories for run $2." >&2
        exit 1
    fi
    python3 "$capture_dir/screenshots.py" --refresh "$baseline_dir" "$work_dir/captures" "${updates[@]}"
    exit
fi

select_suite "$1"
image="${NHOST_DASHBOARD_VERSION:-dashboard:0.0.0-dev}"
http_port="${DOCS_SCREENSHOT_HTTP_PORT:-${QUICKSTART_HTTP_PORT:-8443}}"
postgres_port="${DOCS_SCREENSHOT_POSTGRES_PORT:-${QUICKSTART_POSTGRES_PORT:-55432}}"

if ! docker image inspect "$image" >/dev/null; then
    echo "Build and load the dashboard image first: make -C dashboard dev-env-cli-build" >&2
    exit 1
fi
if [[ "$with_clamav" == true ]] && ! docker image inspect clamav:0.0.0-dev >/dev/null; then
    echo "Build and load the ClamAV image first: make -C services/storage build-docker-image-clamav-dev" >&2
    exit 1
fi

work_dir="$(mktemp -d "${TMPDIR:-/tmp}/nhost-docs-screenshots-XXXXXXXX")"
project_dir="$work_dir/project"
mkdir "$project_dir"

project_args=(
    --root-folder .
    --nhost-folder nhost
    --dot-nhost-folder .nhost
    --project-name "${work_dir##*/}"
    --branch screenshots
    --local-subdomain local
)

cleanup() {
    if [[ -f "$project_dir/.nhost/docker-compose.yaml" ]]; then
        (cd "$project_dir" && nhost "${project_args[@]}" down --volumes)
    fi
    rm -rf "$work_dir"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

(
    cd "$project_dir"
    nhost "${project_args[@]}" init --remote=false
    if [[ "$1" == guides ]]; then
        sed -e 's/^enableRemoteSchemaPermissions = false$/enableRemoteSchemaPermissions = true/' \
            -e '/^\[auth\.oauth2Provider\]$/,/^\[/s|^enabled = false$|enabled = true\
loginURL = "http://localhost:3000/oauth2/login"|' \
            nhost/nhost.toml > "$work_dir/guide-config.toml"
        mv "$work_dir/guide-config.toml" nhost/nhost.toml
        cp -R "$capture_dir/fixtures/functions/." functions/
        graphql_package="$(cd "$dashboard_dir" && node -p 'require("node:path").dirname(require.resolve("graphql/package.json"))')"
        mkdir -p functions/_utils
        cp -RL "$graphql_package" functions/_utils/graphql
        chmod -R u+w functions/_utils/graphql
    fi
    run_args=()
    if [[ "$with_clamav" == true ]]; then
        cp -R "$capture_dir/fixtures/clamav" "$work_dir/clamav"
        printf '\n[storage.antivirus]\nserver = "tcp://run-clamav:3310"\n' >> nhost/nhost.toml
        run_args+=(--run-service "$work_dir/clamav/run.toml"
            --run-service-volume "clamav=$work_dir/clamav:/clamav-fixture")
    fi
    nhost "${project_args[@]}" up --down-on-error --disable-tls=false \
        --dashboard-version "$image" --http-port "$http_port" --postgres-port "$postgres_port" \
        "${run_args[@]}"
    if [[ "$with_clamav" == true ]]; then
        if ! nhost "${project_args[@]}" dev compose exec -T run-clamav \
            clamdscan --config-file=/clamav-fixture/clamd.conf --ping=30:1; then
            nhost "${project_args[@]}" dev compose logs run-clamav
            exit 1
        fi
    fi
)

export DOCS_SCREENSHOT_HTTP_PORT="$http_port"
export DOCS_SCREENSHOT_DIR="$work_dir/screenshots"
export DOCS_SCREENSHOT_PROJECT_DIR="$project_dir"
cd "$dashboard_dir"
playwright_args=()
if [[ "$mode" == --check ]]; then
    report_dir="$DOCS_SCREENSHOT_REPORT_DIR/$1"
    playwright_args+=(--output "$report_dir/traces")
    mkdir -p "$DOCS_SCREENSHOT_DIR"
fi
playwright_status=0
pnpm exec playwright test --config=e2e/docs-screenshots/playwright.config.ts \
    "${playwright_args[@]}" "${filters[@]/#//docs-screenshots/}" || playwright_status=$?
if (( playwright_status != 0 )); then
    if [[ "$mode" != --check ]] || (( playwright_status == 130 || playwright_status == 143 )); then
        exit "$playwright_status"
    fi
    echo "Playwright failed. Checking available screenshots; failed tests may have missing captures." >&2
fi

screenshot_args=(--refresh)
if [[ "$mode" == --check ]]; then
    screenshot_args=(--check "$report_dir")
fi
python3 "$capture_dir/screenshots.py" "${screenshot_args[@]}" "$baseline_dir" "$DOCS_SCREENSHOT_DIR" "${files[@]}"
if (( playwright_status != 0 )); then
    exit "$playwright_status"
fi

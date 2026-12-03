#!/usr/bin/env bash
set -euo pipefail

case "${1:-}" in
    quickstarts)
        sections=(getting-started/quickstart)
        files=(quickstarts/react/{sql-editor,permissions}.png)
        ;;
    tutorials)
        sections=(getting-started/tutorials)
        files=(tutorials/todos/{1,2,3,4,5}.png tutorials/uploads/{1,2,3,4}.png)
        ;;
    guides)
        sections=(getting-started/local-development platform/cli products)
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
            storage/av_03.png
        )
        ;;
    *)
        echo "Usage: $0 {quickstarts|tutorials|guides}" >&2
        exit 2
        ;;
esac

dashboard_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
image="${NHOST_DASHBOARD_VERSION:-dashboard:0.0.0-dev}"
http_port="${DOCS_SCREENSHOT_HTTP_PORT:-${QUICKSTART_HTTP_PORT:-8443}}"
postgres_port="${DOCS_SCREENSHOT_POSTGRES_PORT:-${QUICKSTART_POSTGRES_PORT:-55432}}"

if ! docker image inspect "$image" >/dev/null; then
    echo "Build and load the dashboard image first: make -C dashboard dev-env-cli-build" >&2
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
        cp -R "$dashboard_dir/e2e/docs-screenshots/fixtures/functions/." functions/
        graphql_package="$(cd "$dashboard_dir" && node -p 'require("node:path").dirname(require.resolve("graphql/package.json"))')"
        mkdir -p functions/_utils
        cp -RL "$graphql_package" functions/_utils/graphql
        chmod -R u+w functions/_utils/graphql
    fi
    nhost "${project_args[@]}" up --down-on-error --disable-tls=false \
        --dashboard-version "$image" --http-port "$http_port" --postgres-port "$postgres_port"
)

export DOCS_SCREENSHOT_HTTP_PORT="$http_port"
export DOCS_SCREENSHOT_DIR="$work_dir/screenshots"
export DOCS_SCREENSHOT_PROJECT_DIR="$project_dir"
filters=()
for section in "${sections[@]}"; do
    filters+=("/docs-screenshots/$section/")
done
cd "$dashboard_dir"
pnpm exec playwright test --config=e2e/docs-screenshots/playwright.config.ts "${filters[@]}"

for file in "${files[@]}"; do
    if [[ ! -s "$DOCS_SCREENSHOT_DIR/$file" ]]; then
        echo "Missing screenshot: $file" >&2
        exit 1
    fi
done
for file in "${files[@]}"; do
    cp "$DOCS_SCREENSHOT_DIR/$file" "../docs/public/images/$file"
done
echo "Updated ${#files[@]} images in docs/public/images/"

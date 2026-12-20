#!/bin/sh

set -eu

source_container=${1:-postgres-tests}
script_dir=$(dirname "$0")
script_dir=$(cd "$script_dir" >/dev/null && pwd)
upgrade_source="$script_dir/extension-upgrade-source.sql"
current_image=$(docker inspect --format '{{.Config.Image}}' "$source_container")
if [ -n "${POSTGRES_UPGRADE_FROM_IMAGE:-}" ]; then
    previous_image=$POSTGRES_UPGRADE_FROM_IMAGE
else
    pg_major=$(docker exec "$source_container" printenv PG_MAJOR)
    case "$pg_major" in
        17) previous_image=nhost/postgres:17.10-20260610-1 ;;
        18) previous_image=nhost/postgres:18.4-20260610-1 ;;
        *) echo "No upgrade source image for PostgreSQL $pg_major" >&2; exit 1 ;;
    esac
fi
old_container="postgres-extension-upgrade-old-$$"
new_container="postgres-extension-upgrade-new-$$"
volume="postgres-extension-upgrade-data-$$"
no_postgres_old="postgres-extension-upgrade-no-postgres-old-$$"
no_postgres_new="postgres-extension-upgrade-no-postgres-new-$$"
no_postgres_volume="postgres-extension-upgrade-no-postgres-data-$$"

cleanup() {
    docker rm -fv "$old_container" "$new_container" "$no_postgres_old" "$no_postgres_new" >/dev/null 2>&1 || true
    docker volume rm -f "$volume" "$no_postgres_volume" >/dev/null 2>&1 || true
}
trap cleanup EXIT HUP INT TERM

wait_for_source_initialization() {
    container=$1

    for _ in $(seq 1 120); do
        if [ "$(docker inspect --format '{{.State.Running}}' "$container")" != true ]; then
            echo "PostgreSQL stopped before source initialization completed in $container" >&2
            docker logs "$container" >&2
            return 1
        fi

        if docker exec "$container" \
            psql -X -qAt -U postgres -d local \
            -c "SELECT EXISTS (SELECT FROM pg_roles WHERE rolname = 'nhost_hasura')" \
            2>/dev/null | grep -qx t; then
            # The previous image predates the explicit completion log. Its
            # core-dump cleanup loop starts only after all init scripts finish.
            if docker top "$container" -eo pid,comm,args 2>/dev/null |
                grep -q 'sleep 60'; then
                return 0
            fi
        fi
        sleep 0.5
    done

    echo "PostgreSQL did not complete source initialization in $container" >&2
    docker logs "$container" >&2
    return 1
}

wait_for_initialization() {
    container=$1

    for _ in $(seq 1 120); do
        if [ "$(docker inspect --format '{{.State.Running}}' "$container")" != true ]; then
            echo "PostgreSQL stopped before initialization completed in $container" >&2
            docker logs "$container" >&2
            return 1
        fi

        if docker exec "$container" pg_isready -q 2>/dev/null &&
            docker logs "$container" 2>&1 | grep -q 'PostgreSQL initialization complete'; then
            return 0
        fi
        sleep 0.5
    done

    echo "PostgreSQL did not complete initialization in $container" >&2
    docker logs "$container" >&2
    return 1
}

assert_no_missing_timescaledb_error() {
    container=$1

    if docker logs "$container" 2>&1 |
        grep -Eq 'ERROR:[[:space:]]+extension "timescaledb" does not exist'; then
        echo "TimescaleDB absence was logged as an error in $container" >&2
        docker logs "$container" >&2
        return 1
    fi
}

stop_source_container() {
    container=$1

    # The previous entrypoint forwards TERM to a wrapper shell instead of the
    # postmaster, so stop PostgreSQL directly to leave a clean upgrade source.
    docker exec "$container" \
        pg_ctl stop --pgdata=/var/lib/postgresql/data/pgdata --mode=fast --wait \
        >/dev/null 2>&1 || true
    for _ in $(seq 1 120); do
        if [ "$(docker inspect --format '{{.State.Running}}' "$container")" = false ]; then
            docker rm -v "$container" >/dev/null
            return 0
        fi
        sleep 0.5
    done
    echo "The source container did not stop after PostgreSQL shut down" >&2
    docker logs "$container" >&2
    return 1
}

wait_for_initialization "$source_container"
assert_no_missing_timescaledb_error "$source_container"

docker volume create "$volume" >/dev/null
docker run -d --name "$old_container" \
    --env POSTGRES_DEV_INSECURE=1 \
    --volume "$volume:/var/lib/postgresql/data/pgdata" \
    "$previous_image" >/dev/null
wait_for_source_initialization "$old_container"

docker exec -i "$old_container" \
    psql -X -U postgres -d local -v ON_ERROR_STOP=1 -f - <"$upgrade_source"

stop_source_container "$old_container"

docker run -d --name "$new_container" \
    --env POSTGRES_DEV_INSECURE=1 \
    --env SHARED_PRELOAD_LIBRARIES=pg_stat_statements,pg_cron,timescaledb,pg_squeeze,pg_search,pg_durable,pg_ivm \
    --volume "$volume:/var/lib/postgresql/data/pgdata" \
    "$current_image" >/dev/null
wait_for_initialization "$new_container"
assert_no_missing_timescaledb_error "$new_container"

if docker logs "$new_container" 2>&1 |
    grep -q 'WARNING: Failed to update extension postgis'; then
    echo "A PostGIS extension failed to upgrade during startup" >&2
    docker logs "$new_container" >&2
    exit 1
fi

if docker logs "$new_container" 2>&1 | grep -q 'Collation repair failed'; then
    echo "Collation repair failed before the TimescaleDB upgrade" >&2
    docker logs "$new_container" >&2
    exit 1
fi

if ! collation_repaired=$(docker exec "$new_container" \
    psql -X -qAt -U postgres -d local -v ON_ERROR_STOP=1 \
    -c "SELECT count(*) = 2 FROM pg_database
        WHERE datname IN ('local', 'app=old')
          AND datcollversion = pg_database_collation_actual_version(oid)"); then
    echo "Could not inspect collation versions in local and app=old" >&2
    docker logs "$new_container" >&2
    exit 1
fi
if [ "$collation_repaired" != t ]; then
    echo "Collation repair did not refresh both local and app=old on the upgrade boot" >&2
    docker logs "$new_container" >&2
    exit 1
fi

for database in postgres local; do
    if ! timescaledb_is_current=$(docker exec \
        --env PGOPTIONS='-c timescaledb.disable_load=on' \
        "$new_container" psql -X -qAt -U postgres -d "$database" \
        -v ON_ERROR_STOP=1 \
        -c "SELECT installed.extversion = available.default_version
            FROM pg_extension AS installed
            JOIN pg_available_extensions AS available
                ON available.name = installed.extname
            WHERE installed.extname = 'timescaledb'"); then
        echo "Could not inspect TimescaleDB in database $database" >&2
        docker logs "$new_container" >&2
        exit 1
    fi

    if [ "$timescaledb_is_current" != t ]; then
        echo "TimescaleDB was not upgraded to the default version in database $database" >&2
        docker logs "$new_container" >&2
        exit 1
    fi
done

if ! pg_search_dependencies_current=$(docker exec "$new_container" \
    psql -X -qAt -U postgres -d pg_search_without_vector \
    -v ON_ERROR_STOP=1 \
    -c "SELECT count(*) = 2
            AND bool_and(installed.extversion = available.default_version)
        FROM pg_extension AS installed
        JOIN pg_available_extensions AS available
            ON available.name = installed.extname
        WHERE installed.extname IN ('pg_search', 'vector')"); then
    echo "Could not inspect pg_search and vector after the upgrade" >&2
    docker logs "$new_container" >&2
    exit 1
fi
if [ "$pg_search_dependencies_current" != t ]; then
    echo "pg_search and vector were not installed at their default versions in pg_search_without_vector" >&2
    docker logs "$new_container" >&2
    exit 1
fi

if ! docker logs "$new_container" 2>&1 |
    grep -q 'WARNING: Failed to update extension ip4r in database extension_update_failure; continuing startup'; then
    echo "The non-fatal extension update failure was not reported" >&2
    docker logs "$new_container" >&2
    exit 1
fi

if ! docker logs "$new_container" 2>&1 |
    grep -q 'WARNING: Failed to inspect extensions in database aaa_inspect_failure; continuing startup'; then
    echo "A database-specific inspection failure was not reported" >&2
    docker logs "$new_container" >&2
    exit 1
fi

if ! invalid_database_skipped=$(docker exec "$new_container" \
    psql -X -qAt -U postgres -d postgres -v ON_ERROR_STOP=1 \
    -c "SELECT datallowconn AND datconnlimit = -2 FROM pg_database WHERE datname = 'aaa_invalid'"); then
    echo "Could not inspect the invalid upgrade source database" >&2
    exit 1
fi
if [ "$invalid_database_skipped" != t ] ||
    docker logs "$new_container" 2>&1 | grep -q 'Failed to inspect extensions in database aaa_invalid'; then
    echo "The invalid database was not excluded from extension discovery" >&2
    docker logs "$new_container" >&2
    exit 1
fi

if ! hstore_is_current=$(docker exec --env 'PGDATABASE=app=old' "$new_container" \
    psql -X -qAt -U postgres -v ON_ERROR_STOP=1 \
    -c "SELECT installed.extversion = available.default_version
        FROM pg_extension AS installed
        JOIN pg_available_extensions AS available ON available.name = installed.extname
        WHERE installed.extname = 'hstore'"); then
    echo "Could not inspect hstore in app=old" >&2
    docker logs "$new_container" >&2
    exit 1
fi
if [ "$hstore_is_current" != t ] ||
    ! docker logs "$new_container" 2>&1 | grep -q 'Updating extension hstore in database app=old'; then
    echo "hstore was not upgraded in the database named app=old" >&2
    docker logs "$new_container" >&2
    exit 1
fi

if ! search_path_restored=$(docker exec "$new_container" \
    psql -X -qAt -U postgres -d local -v ON_ERROR_STOP=1 \
    -c "SELECT 'search_path=public' = ANY(rolconfig)
        FROM pg_roles WHERE rolname = 'nhost_auth_admin'"); then
    echo "Could not inspect nhost_auth_admin settings" >&2
    exit 1
fi
if [ "$search_path_restored" != t ] ||
    docker logs "$new_container" 2>&1 | grep -q 'Nhost script execution failed'; then
    echo "Nhost SQL was skipped or failed after the extension inspection failure" >&2
    docker logs "$new_container" >&2
    exit 1
fi

docker exec -i "$new_container" \
    psql -X -U postgres -d local -v ON_ERROR_STOP=1 -1 -f - \
    <"$script_dir/plugins.sql"

docker exec -i "$new_container" \
    psql -X -U postgres -d local -v ON_ERROR_STOP=1 -1 -f - <<'SQL'
-- Exercise the existing GiST index as well as the upgraded raster/topology SQL.
SET LOCAL enable_seqscan = off;
DO $$
BEGIN
    IF (SELECT count(*) FROM postgis_upgrade_check
        WHERE ST_Intersects(geom, ST_MakeEnvelope(0, 0, 3, 3, 4326))
          AND ST_Value(rast, 1, 1, 1) = 7) <> 1 THEN
        RAISE EXCEPTION 'PostGIS geometry/raster data did not survive the upgrade';
    END IF;
    IF (SELECT count(*) FROM postgis_upgrade_topology.node
        WHERE ST_Equals(geom, ST_SetSRID(ST_MakePoint(1, 2), 4326))) <> 1 THEN
        RAISE EXCEPTION 'PostGIS topology data did not survive the upgrade';
    END IF;
END;
$$;
SQL

# This source cannot use the main fixture: it deliberately installs
# TimescaleDB in the postgres maintenance database.
docker volume create "$no_postgres_volume" >/dev/null
docker run -d --name "$no_postgres_old" \
    --env POSTGRES_DEV_INSECURE=1 \
    --volume "$no_postgres_volume:/var/lib/postgresql/data/pgdata" \
    "$previous_image" >/dev/null
wait_for_source_initialization "$no_postgres_old"

docker exec -i "$no_postgres_old" \
    psql -X -U postgres -d local -v ON_ERROR_STOP=1 -f - <<'SQL'
CREATE EXTENSION timescaledb;
CREATE EXTENSION hstore VERSION '1.7';
CREATE TABLE upgrade_check (time timestamptz NOT NULL);
SELECT create_hypertable('upgrade_check', 'time');
UPDATE pg_database SET datcollversion = '0' WHERE datname = 'local';
SQL
docker exec "$no_postgres_old" \
    psql -X -U postgres -d local -v ON_ERROR_STOP=1 -c 'DROP DATABASE postgres;'
stop_source_container "$no_postgres_old"

docker run -d --name "$no_postgres_new" \
    --env POSTGRES_DEV_INSECURE=1 \
    --env SHARED_PRELOAD_LIBRARIES=pg_stat_statements,pg_cron,timescaledb,pg_squeeze,pg_search,pg_durable,pg_ivm \
    --volume "$no_postgres_volume:/var/lib/postgresql/data/pgdata" \
    "$current_image" >/dev/null
wait_for_initialization "$no_postgres_new"

if docker logs "$no_postgres_new" 2>&1 |
    grep -Eq 'Collation repair failed|Failed to prepare extension upgrades|Nhost script execution failed'; then
    echo "Collation repair, extension upgrades or Nhost SQL failed without a postgres database" >&2
    docker logs "$no_postgres_new" >&2
    exit 1
fi

# Querying the hypertable also catches a TimescaleDB SQL version that still
# references a library removed from the new image.
docker exec "$no_postgres_new" \
    psql -X -qAt -U postgres -d local -v ON_ERROR_STOP=1 \
    -c 'SELECT count(*) FROM upgrade_check' | grep -qx 0

docker exec -i "$no_postgres_new" \
    psql -X -U postgres -d local -v ON_ERROR_STOP=1 -1 -f - \
    <"$script_dir/plugins.sql"

echo "PostgreSQL upgraded extensions from $previous_image"

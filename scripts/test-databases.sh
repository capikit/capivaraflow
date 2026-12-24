#!/bin/sh
# Runs the tests of stored data on the databases other than SQLite: a Postgres,
# a MySQL and a MariaDB for tests, empty or not (each test makes its own
# database or schema). It starts them with Docker and removes them at the end.
set -eu
cd "$(dirname "$0")/.."

names=""
trap 'docker rm -f $names >/dev/null 2>&1 || true' EXIT INT TERM

# start NAME IMAGE PORT ENV
start() {
	docker run -d --rm --name "$1" -e "$4" -p "127.0.0.1::$3" "$2" >/dev/null
	names="$names $1"
}
port() { docker port "$1" "$2" | head -n 1 | sed 's/.*://'; }
# ready NAME COMMAND…: over TCP, since the first start answers on its socket
# while it still sets itself up.
ready() {
	name="$1"
	shift
	i=0
	until docker exec "$name" "$@" >/dev/null 2>&1; do
		i=$((i + 1))
		if [ "$i" -gt 90 ]; then
			echo "$name did not start:" >&2
			docker logs --tail 20 "$name" >&2
			exit 1
		fi
		sleep 1
	done
}

id="capi-test-$$"
start "$id-postgres" postgres:17 5432 POSTGRES_HOST_AUTH_METHOD=trust
start "$id-mysql" mysql:8 3306 MYSQL_ALLOW_EMPTY_PASSWORD=1
start "$id-mariadb" mariadb:11 3306 MARIADB_ALLOW_EMPTY_ROOT_PASSWORD=1
ready "$id-postgres" pg_isready -h 127.0.0.1 -U postgres
ready "$id-mysql" mysql -h 127.0.0.1 -uroot -e "CREATE DATABASE capi"
ready "$id-mariadb" mariadb -h 127.0.0.1 -uroot -e "CREATE DATABASE capi"

# try DRIVER DSN VARIABLE SERVER
try() {
	env "$3=$4" go test -count=1 ./internal/store/migrations &&
		CAPIVARAFLOW_TEST_DB_DRIVER="$1" CAPIVARAFLOW_TEST_DB_DSN="$2" go test -count=1 -run 'Elsewhere$' ./internal/store
}
logs="$(mktemp -d)"
p="postgres://postgres@127.0.0.1:$(port "$id-postgres" 5432)/postgres?sslmode=disable"
m="root@tcp(127.0.0.1:$(port "$id-mysql" 3306))/"
a="root@tcp(127.0.0.1:$(port "$id-mariadb" 3306))/"
go vet ./internal/store/... # builds once for the three
(try postgres "$p" CAPIVARAFLOW_TEST_POSTGRES "$p" && touch "$logs/postgres.ok") >"$logs/postgres" 2>&1 &
(try mysql "${m}capi" CAPIVARAFLOW_TEST_MYSQL "$m" && touch "$logs/mysql.ok") >"$logs/mysql" 2>&1 &
(try mysql "${a}capi" CAPIVARAFLOW_TEST_MYSQL "$a" && touch "$logs/mariadb.ok") >"$logs/mariadb" 2>&1 &
wait
failed=0
for db in postgres mysql mariadb; do
	echo "== $db"
	cat "$logs/$db"
	[ -e "$logs/$db.ok" ] || failed=1
done
rm -r "$logs"
exit "$failed"

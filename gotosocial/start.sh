#!/bin/sh
set -eu
if [ ! -e storage/.kadran-admin ]; then
  GTS_BIND_ADDRESS=127.0.0.1 /gotosocial/gotosocial server start & first=$!
  tries=0
  until wget -q -O /dev/null http://127.0.0.1:8080/readyz; do
    tries=$((tries+1)); [ $tries -lt 150 ] || exit 1; sleep 2
  done
  /gotosocial/gotosocial admin account create --username admin --email "admin@$GTS_HOST" --password "$ADMIN_PASSWORD"
  /gotosocial/gotosocial admin account promote --username admin
  kill $first; wait $first || true
  touch storage/.kadran-admin
fi
exec "$@"

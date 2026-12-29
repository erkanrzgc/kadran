#!/bin/sh
set -eu
superset db upgrade
if [ ! -e /app/superset_home/.kadran ]; then
  superset fab create-admin --username admin --firstname Admin --lastname User --email admin@example.com --password "$ADMIN_PASSWORD"
  superset init
  touch /app/superset_home/.kadran
fi
exec "$@"

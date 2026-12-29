#!/bin/sh
set -eu
[ -e /pb_data/data.db ] || pocketbase superuser upsert admin@example.com "$ADMIN_PASSWORD" --dir /pb_data
exec "$@"

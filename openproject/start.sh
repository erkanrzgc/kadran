#!/bin/sh
set -eu
cd /app
./docker/prod/seeder
./docker/prod/worker &
exec "$@"

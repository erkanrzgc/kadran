#!/bin/sh
set -eu
( cd /dist/backend && pnpm exec prisma migrate deploy )
exec "$@"

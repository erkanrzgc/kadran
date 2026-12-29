#!/bin/sh
set -eu
[ -e /etc/ocis/ocis.yaml ] || ocis init --insecure no --admin-password "$IDM_ADMIN_PASSWORD"
exec "$@"

#!/bin/sh
set -eu
db_url=${DATABASE_URL:?this app needs a database}
rest=${db_url#*://}
db_user=${rest%%:*} rest=${rest#*:}
db_password=${rest%%@*} rest=${rest#*@}
db_host=${rest%%:*} rest=${rest#*:}
db_port=${rest%%/*} db_name=${rest#*/}
export HOST="${db_host}"
export PASSWORD="${db_password}"
export PORT="${db_port}"
export USER="${db_user}"
if [ ! -e /var/lib/odoo/.kadran ]; then
  /entrypoint.sh odoo -d "$db_name" -i base --without-demo=all --no-http --stop-after-init
  echo "import os; env.ref('base.user_admin').password = os.environ['ADMIN_PASSWORD']; env.cr.commit()" | /entrypoint.sh odoo shell -d "$db_name" --no-http
  touch /var/lib/odoo/.kadran
fi
set -- "$@" -d "$db_name" --proxy-mode --no-database-list
exec "$@"

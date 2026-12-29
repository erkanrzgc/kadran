#!/bin/sh
set -eu
db_url=${DATABASE_URL:?this app needs a database}
rest=${db_url#*://}
db_user=${rest%%:*} rest=${rest#*:}
db_password=${rest%%@*} rest=${rest#*@}
db_host=${rest%%:*} rest=${rest#*:}
db_port=${rest%%/*} db_name=${rest#*/}
export MB_DB_DBNAME="${db_name}"
export MB_DB_HOST="${db_host}"
export MB_DB_PASS="${db_password}"
export MB_DB_PORT="${db_port}"
export MB_DB_USER="${db_user}"
exec "$@"

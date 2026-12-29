#!/bin/sh
set -eu
db_url=${DATABASE_URL:?this app needs a database}
rest=${db_url#*://}
db_user=${rest%%:*} rest=${rest#*:}
db_password=${rest%%@*} rest=${rest#*@}
db_host=${rest%%:*} rest=${rest#*:}
db_port=${rest%%/*} db_name=${rest#*/}
export PGDATABASE="${db_name}"
export PGHOST="${db_host}"
export PGPASSWORD="${db_password}"
export PGPORT="${db_port}"
export PGUSER="${db_user}"
export POSTGRES_PASSWORD="${db_password}"
export POSTGRES_USER="${db_user}"
export SYMFONY__ENV__DATABASE_HOST="${db_host}"
export SYMFONY__ENV__DATABASE_NAME="${db_name}"
export SYMFONY__ENV__DATABASE_PASSWORD="${db_password}"
export SYMFONY__ENV__DATABASE_PORT="${db_port}"
export SYMFONY__ENV__DATABASE_USER="${db_user}"
exec "$@"

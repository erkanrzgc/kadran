#!/bin/sh
set -eu
db_url=${DATABASE_URL:?this app needs a database}
rest=${db_url#*://}
db_user=${rest%%:*} rest=${rest#*:}
db_password=${rest%%@*} rest=${rest#*@}
db_host=${rest%%:*} rest=${rest#*:}
db_port=${rest%%/*} db_name=${rest#*/}
export POSTGRES_DB="${db_name}"
export POSTGRES_HOST="${db_host}"
export POSTGRES_PASSWORD="${db_password}"
export POSTGRES_PORT="${db_port}"
export POSTGRES_USER="${db_user}"
exec "$@"

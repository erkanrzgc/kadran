#!/bin/sh
set -eu
db_url=${DATABASE_URL:?this app needs a database}
rest=${db_url#*://}
db_user=${rest%%:*} rest=${rest#*:}
db_password=${rest%%@*} rest=${rest#*@}
db_host=${rest%%:*} rest=${rest#*:}
db_port=${rest%%/*} db_name=${rest#*/}
export DOLI_DB_HOST="${db_host}"
export DOLI_DB_HOST_PORT="${db_port}"
export DOLI_DB_NAME="${db_name}"
export DOLI_DB_PASSWORD="${db_password}"
export DOLI_DB_USER="${db_user}"
exec "$@"

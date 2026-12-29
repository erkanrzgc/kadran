#!/bin/sh
set -eu
db_url=${DATABASE_URL:?this app needs a database}
rest=${db_url#*://}
db_user=${rest%%:*} rest=${rest#*:}
db_password=${rest%%@*} rest=${rest#*@}
db_host=${rest%%:*} rest=${rest#*:}
db_port=${rest%%/*} db_name=${rest#*/}
export DB_DATABASE="${db_name}"
export DB_HOST="${db_host}"
export DB_PASSWORD="${db_password}"
export DB_PORT="${db_port}"
export DB_USERNAME="${db_user}"
exec "$@"

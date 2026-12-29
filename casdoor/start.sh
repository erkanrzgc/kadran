#!/bin/sh
set -eu
db_url=${DATABASE_URL:?this app needs a database}
rest=${db_url#*://}
db_user=${rest%%:*} rest=${rest#*:}
db_password=${rest%%@*} rest=${rest#*@}
db_host=${rest%%:*} rest=${rest#*:}
db_port=${rest%%/*} db_name=${rest#*/}
export dataSourceName="user=${db_user} password=${db_password} host=${db_host} port=${db_port} sslmode=disable dbname=${db_name}"
export dbName="${db_name}"
exec "$@"

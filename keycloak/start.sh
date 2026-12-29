#!/bin/sh
set -eu
db_url=${DATABASE_URL:?this app needs a database}
rest=${db_url#*://}
db_user=${rest%%:*} rest=${rest#*:}
db_password=${rest%%@*} rest=${rest#*@}
db_host=${rest%%:*} rest=${rest#*:}
db_port=${rest%%/*} db_name=${rest#*/}
export KC_DB_PASSWORD="${db_password}"
export KC_DB_URL="jdbc:postgresql://${db_host}:${db_port}/${db_name}"
export KC_DB_USERNAME="${db_user}"
exec "$@"

#!/bin/sh
set -eu
db_url=${DATABASE_URL:?this app needs a database}
rest=${db_url#*://}
db_user=${rest%%:*} rest=${rest#*:}
db_password=${rest%%@*} rest=${rest#*@}
db_host=${rest%%:*} rest=${rest#*:}
db_port=${rest%%/*} db_name=${rest#*/}
export SONAR_JDBC_PASSWORD="${db_password}"
export SONAR_JDBC_URL="jdbc:postgresql://${db_host}:${db_port}/${db_name}"
export SONAR_JDBC_USERNAME="${db_user}"
exec "$@"

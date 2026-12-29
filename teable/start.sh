#!/bin/sh
set -eu
db_url=${DATABASE_URL:?this app needs a database}
rest=${db_url#*://}
db_user=${rest%%:*} rest=${rest#*:}
db_password=${rest%%@*} rest=${rest#*@}
db_host=${rest%%:*} rest=${rest#*:}
db_port=${rest%%/*} db_name=${rest#*/}
redis_url=${REDIS_URL:?this app needs Redis}
rest=${redis_url#*://}
redis_user=${rest%%:*} rest=${rest#*:}
redis_password=${rest%%@*} rest=${rest#*@}
redis_host=${rest%%:*} rest=${rest#*:}
redis_port=${rest%%/*} redis_name=${rest#*/}
export BACKEND_CACHE_REDIS_URI="${redis_url}"
export PRISMA_DATABASE_URL="${db_url}"
exec "$@"

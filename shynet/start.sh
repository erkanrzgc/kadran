#!/bin/sh
set -eu
db_url=${DATABASE_URL:?this app needs a database}
rest=${db_url#*://}
db_user=${rest%%:*} rest=${rest#*:}
db_password=${rest%%@*} rest=${rest#*@}
db_host=${rest%%:*} rest=${rest#*:}
db_port=${rest%%/*} db_name=${rest#*/}
export DB_HOST="${db_host}"
export DB_NAME="${db_name}"
export DB_PASSWORD="${db_password}"
export DB_PORT="${db_port}"
export DB_USER="${db_user}"
( until python manage.py shell -c "import os, uuid; from core.models import User; User.objects.exists() or User.objects.create_superuser(str(uuid.uuid4()), email=os.environ['ADMIN_EMAIL'], password=os.environ['ADMIN_PASSWORD'])"; do sleep 3; done ) &
exec "$@"

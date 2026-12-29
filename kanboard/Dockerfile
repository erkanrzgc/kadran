FROM kanboard/kanboard@sha256:b6f8947d588fdb71e2bd7bca22cd9f07ca8b04366265fa20b81ca41b2cd628ce
USER 0
RUN printf '#!/bin/sh\nwhile sleep 86400; do cd /var/www/app && ./cli cronjob; done\n' > /etc/services.d/cron/run && mkdir -p /etc/nginx/ssl && chown -R 100:101 /etc/services.d /etc/nginx/ssl /var/lib/nginx /var/log /run && sed -i '/443 ssl/d;/ssl_/d' /etc/nginx/nginx.conf
USER 100
ENTRYPOINT ["/usr/bin/s6-svscan","/etc/services.d"]
CMD []

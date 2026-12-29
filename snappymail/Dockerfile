FROM djmaze/snappymail@sha256:fde20b42f6f9fcfdba0b7304abd6d341cb4461943e657e6c5110ca3ef6e3e28f
USER 0
RUN mkdir -p /usr/local/etc/php-fpm.d /usr/local/etc/php/conf.d /etc/nginx /var/lib/nginx /var/log/nginx /run && chown -R 82:82 /usr/local/etc/php-fpm.d /usr/local/etc/php/conf.d /etc/nginx /var/lib/nginx /var/log/nginx /run
RUN sed -i 's|su - www-data -s /bin/sh -c|sh -c|' /entrypoint.sh && sed -i '/^user=root/d' /supervisor.conf
USER 82

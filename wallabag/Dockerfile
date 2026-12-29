FROM wallabag/wallabag@sha256:957dd984804462367132482c37d7bd1512cabe8a9503ec22e06efddc2872942b
USER 0
RUN mkdir -p /etc/s6 /etc/php83/conf.d /etc/nginx /var/log /run /var/lib/nginx /var/www/wallabag/app/config /var/www/wallabag/var /var/www/wallabag/data /var/www/wallabag/web/assets/images && chown -R 65534:65534 /etc/s6 /etc/php83/conf.d /etc/nginx /var/log /run /var/lib/nginx /var/www/wallabag/app/config /var/www/wallabag/var /var/www/wallabag/data /var/www/wallabag/web/assets/images
RUN sed -i -e 's#su -c \(".*"\) -s /bin/sh nobody#sh -c \1#' -e 's#echo "WARN: Postgres database is already configured.*#[ -n "$(psql -qAt -c "\\\\dt wallabag_user")" ] || install_wallabag#' /entrypoint.sh
COPY wallabag/start.sh /kadran/start.sh
USER 65534
ENTRYPOINT ["/bin/sh","/kadran/start.sh","/entrypoint.sh"]
CMD ["wallabag"]

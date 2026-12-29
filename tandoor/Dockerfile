FROM vabene1111/recipes@sha256:03b17d8e70b94ea940df0e2d4ce39eacf25f89e8e1d15faeab44d69db6aea2d4
USER 0
RUN mkdir -p /opt/recipes/http.d /opt/recipes/staticfiles /run/nginx /var/lib/nginx /var/log/nginx && chown -R 1000:1000 /opt/recipes/http.d /opt/recipes/staticfiles /run/nginx /var/lib/nginx /var/log/nginx
COPY tandoor/start.sh /kadran/start.sh
USER 1000
ENTRYPOINT ["/bin/sh","/kadran/start.sh","/sbin/tini","--","/opt/recipes/boot.sh"]
CMD []

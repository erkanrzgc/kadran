FROM activepieces/activepieces@sha256:bd0e6e935689f8a644a912db9511c2d71b944d90a15e128b1eff7535eb1adf39
USER 0
RUN chown -R 1000:1000 /usr/src/app /var/lib/nginx /var/log/nginx /run /etc/nginx || true
COPY activepieces/start.sh /kadran/start.sh
USER 1000
ENTRYPOINT ["/bin/sh","/kadran/start.sh","tini","--","./docker-entrypoint.sh"]
CMD []

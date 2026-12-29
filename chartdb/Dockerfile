FROM ghcr.io/chartdb/chartdb@sha256:88664866464034f3fb3f6840f149e5beb6cc40d1b1665dbd787ab54b876d751c
USER 0
RUN mkdir -p /var/cache/nginx /run && chown -R 101:101 /var/cache/nginx /run /etc/nginx /usr/share/nginx/html
USER 101

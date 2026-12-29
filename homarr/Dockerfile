FROM ghcr.io/homarr-labs/homarr@sha256:b0b3ce2b5c025331b78c899938eefc56e073bfe973cb387a0d44957cf60ef33a
USER 0
RUN mkdir -p /run/nginx /var/cache/nginx /var/log/nginx /var/lib/nginx /app/apps/nextjs/.next/cache && chown -R 1000:1000 /run/nginx /var/cache/nginx /var/log/nginx /var/lib/nginx /etc/nginx /app/apps/nextjs/.next/cache
USER 1000

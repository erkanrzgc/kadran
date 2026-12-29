FROM rssbridge/rss-bridge@sha256:a7e7e03816b19b18a852ff1a38a5c211df45663427da97b22e323bc8df6445e3
USER 0
RUN mkdir -p /var/lib/nginx /var/log/nginx /run/php /run /app/cache && chown -R 33:33 /var/lib/nginx /var/log/nginx /run/php /run /app/cache
USER 33

FROM swaggerapi/swagger-ui@sha256:a6c9dae9b7bf7aa691ad8cf76574d0a9c3c8ce6e0d3946d6bb55acc36f24c4e5
USER 0
RUN mkdir -p /var/cache/nginx /run && chown -R 101:101 /var/cache/nginx /run /etc/nginx /usr/share/nginx/html
USER 101

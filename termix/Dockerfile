FROM ghcr.io/lukegus/termix@sha256:7d91608715874d2739ddb3f8a5510046ee155fee125559d08174b4b24380a314
USER 0
RUN mkdir -p /app/data /app/nginx /app/uploads /tmp/nginx && chown -R 1000:1000 /app/data /app/nginx /app/uploads /tmp/nginx
USER 1000

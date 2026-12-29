FROM quay.io/hedgedoc/hedgedoc@sha256:32f8b20bf88a156b0b45a82943d532ee2b09586bb3b06b49e67d95489caa4335
COPY hedgedoc/start.sh /kadran/start.sh
USER 10000
ENTRYPOINT ["/bin/sh","/kadran/start.sh","/usr/local/bin/docker-entrypoint.sh"]
CMD ["node","app.js"]

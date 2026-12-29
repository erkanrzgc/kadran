FROM arangodb@sha256:057850a585157fb7d70817a39ee42242155780379573e5d8638d1f2ce593b38e
USER 0
RUN mkdir -p /var/lib/arangodb3 /var/lib/arangodb3-apps /var/log/arangodb3 /etc/arangodb3 /tmp/arangodb3 && chown -R 1000:1000 /var/lib/arangodb3 /var/lib/arangodb3-apps /var/log/arangodb3 /etc/arangodb3 /tmp/arangodb3
USER 1000
ENTRYPOINT ["arangod"]
CMD ["--server.endpoint","http://0.0.0.0:8529","--server.authentication","false","--log.output","-"]

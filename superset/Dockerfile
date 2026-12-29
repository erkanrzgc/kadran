FROM apache/superset@sha256:16b50bbef6648912a79e3293d418fefa743ce555d36c5af6b85d859119ed7f88
COPY superset/start.sh /kadran/start.sh
USER 1000
ENTRYPOINT ["/bin/sh","/kadran/start.sh"]
CMD ["/app/docker/entrypoints/run-server.sh"]

FROM openproject/openproject@sha256:f3c7aa0e1e910b5bd414bf854b31645f7414da4a2e6697053b1324b08b1ae1e6
COPY openproject/start.sh /kadran/start.sh
USER 1000
ENTRYPOINT ["/bin/sh","/kadran/start.sh","./docker/prod/entrypoint-slim.sh"]
CMD ["./docker/prod/web"]

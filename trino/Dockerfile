FROM trinodb/trino@sha256:0d22d9d4333a49dbb3194118d9a14e6726ed90f7eb76afdfe883df90a8b6ece1
USER 0
RUN echo http-server.process-forwarded=true >> /etc/trino/config.properties
USER 1000

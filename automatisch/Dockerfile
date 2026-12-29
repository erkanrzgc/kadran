FROM automatischio/automatisch@sha256:3bace7a12d5fb3f5b1305a6a52232270e0e0abd8465a8b78baacb07f6ea89594
USER 0
RUN mkdir -p /automatisch/logs /automatisch/storage /automatisch/packages/backend/logs /automatisch/packages/backend/storage && chown -R 1000:1000 /automatisch/logs /automatisch/storage /automatisch/packages/backend/logs /automatisch/packages/backend/storage
COPY automatisch/start.sh /kadran/start.sh
USER 1000
ENTRYPOINT ["/bin/sh","/kadran/start.sh","sh","/entrypoint.sh"]
CMD []

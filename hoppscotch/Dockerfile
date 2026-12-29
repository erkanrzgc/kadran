FROM hoppscotch/hoppscotch@sha256:a4d0b2292289cee5f182a0952e291df9705834b9124a0423361da5b1807fd3fd
COPY hoppscotch/start.sh /kadran/start.sh
USER 1000
ENTRYPOINT ["/bin/sh","/kadran/start.sh","tini","--"]
CMD ["node","/usr/src/app/aio_run.mjs"]

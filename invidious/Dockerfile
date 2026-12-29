FROM quay.io/invidious/invidious@sha256:90115ee1781332e988d357249fd2b2460244a8ef380a0c0772ad7fbe1318427f
COPY invidious/start.sh /kadran/start.sh
USER 1000
ENTRYPOINT ["/bin/sh","/kadran/start.sh","/sbin/tini","--"]
CMD ["/invidious/invidious"]

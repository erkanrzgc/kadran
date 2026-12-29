FROM miniflux/miniflux@sha256:7dee4a95e5b8a954f95568d5ac9dac4571e7ff41a4432cbe9d59d5f8e4b0a58a
COPY miniflux/start.sh /kadran/start.sh
USER 65534
ENTRYPOINT ["/bin/sh","/kadran/start.sh"]
CMD ["/usr/bin/miniflux"]

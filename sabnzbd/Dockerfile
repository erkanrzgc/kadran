FROM ghcr.io/home-operations/sabnzbd@sha256:ad31f86a7bcbdb6503ccef8e1df94b02271106de9d857de4ce9f303f3a46b810
COPY sabnzbd/start.sh /kadran/start.sh
USER 65534
ENTRYPOINT ["/bin/sh","/kadran/start.sh","/usr/bin/catatonit","--","/entrypoint.sh"]
CMD []

FROM ghcr.io/plausible/community-edition@sha256:f92a0d7f608187ae6163fb9a033281d0a0c1d4fcb895205676432eff82c9aec4
USER 999
CMD ["sh","-c","/entrypoint.sh db migrate && exec /entrypoint.sh run"]

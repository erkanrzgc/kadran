FROM owncloud/ocis@sha256:0a0b1bb4967e560a1298c74e73ee87bc07ca7faffc6ff9327ca0442f74526b71
COPY ocis/start.sh /kadran/start.sh
USER 1000
ENTRYPOINT ["/bin/sh","/kadran/start.sh","/usr/bin/ocis"]
CMD ["server"]

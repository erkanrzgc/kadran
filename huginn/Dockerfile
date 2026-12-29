FROM ghcr.io/huginn/huginn@sha256:eccf50ea2515ef04019a3e588ed9e51cc708fede031a70e125b51a223e500fc5
COPY huginn/start.sh /kadran/start.sh
USER 1001
ENTRYPOINT ["/bin/sh","/kadran/start.sh"]
CMD ["/scripts/init"]

FROM fireflyiii/core@sha256:872d7a85ec354a008f386806865b89614ec3b9fb06563374be42f3c7ff12bd0c
COPY firefly-iii/start.sh /kadran/start.sh
USER 33
ENTRYPOINT ["/bin/sh","/kadran/start.sh","docker-php-serversideup-entrypoint"]
CMD ["/init"]

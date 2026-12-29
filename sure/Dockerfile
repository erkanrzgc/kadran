FROM ghcr.io/we-promise/sure@sha256:e0b7770bfcbeb6ea02a9508bd53b12ee20822c1c43111c7e73a204210ab99d67
COPY sure/start.sh /kadran/start.sh
USER 1000
ENTRYPOINT ["/bin/sh","/kadran/start.sh","/rails/bin/docker-entrypoint"]
CMD ["./bin/rails","server"]

FROM nats@sha256:fa092d225d8f01cf6a2e8dd0cb51f2dc9457a4cabc47996c18eb1c0bd79aa523
USER 1000
ENTRYPOINT ["/bin/sh","-c","exec nats-server -js -sd /data --user app --pass \"$NATS_PASSWORD\""]
CMD []

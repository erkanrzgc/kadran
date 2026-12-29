FROM glanceapp/glance@sha256:fc61df09f3fcd996df2a860687af6103556bcf88477c9b6a58b2754ef295a24a
COPY glance/start.sh /kadran/start.sh
USER 1000
ENTRYPOINT ["/bin/sh","/kadran/start.sh","/app/glance","--config","/app/config/glance.yml"]
CMD []

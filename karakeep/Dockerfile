FROM ghcr.io/karakeep-app/karakeep@sha256:b6edd18580d4db13093fcddc6cd1fafc9787524a265c4060352f34c91ca8c9d2
USER 0
RUN mkdir -p /run /data && chown -R 1000:1000 /run /data
RUN chown -R 1000:1000 /etc/s6-overlay
USER 1000

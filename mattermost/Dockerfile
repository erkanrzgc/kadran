FROM mattermost/mattermost-team-edition@sha256:a622768eb335d90f323f1be9358f62eaa642b0483daf25012bf9a9c1e0c7d956
USER 0
COPY --from=busybox@sha256:d08c8fa1bd2ff48a2e28bab531d5076edf66eed42730a526557206210ebe529c /bin/busybox /bin/sh
COPY mattermost/start.sh /kadran/start.sh
USER 2000
ENTRYPOINT ["/bin/sh","/kadran/start.sh"]
CMD ["/mattermost/bin/mattermost"]

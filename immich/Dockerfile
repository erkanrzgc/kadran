FROM ghcr.io/immich-app/immich-server@sha256:f77527b0defb6cb2a031913d654664096258383d80888cae77c15661b9593907
COPY immich/start.sh /kadran/start.sh
USER 1000
ENTRYPOINT ["/bin/sh","/kadran/start.sh","tini","--","/bin/bash","-c"]
CMD ["start.sh"]

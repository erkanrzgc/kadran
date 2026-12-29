FROM infisical/infisical@sha256:d557edb65d346e072f7ce5e75692a60482438dd9d11b9398c3d6be6c5c470336
COPY infisical/start.sh /kadran/start.sh
USER 1001
ENTRYPOINT ["/bin/sh","/kadran/start.sh","docker-entrypoint.sh"]
CMD ["./standalone-entrypoint.sh"]

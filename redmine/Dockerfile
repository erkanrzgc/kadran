FROM redmine@sha256:a54ed612244f5f00e206725ba95b60219c24b7a20514462ccb690e2702445c36
COPY redmine/start.sh /kadran/start.sh
USER 999
ENTRYPOINT ["/bin/sh","/kadran/start.sh","/docker-entrypoint.sh"]
CMD ["rails","server","-b","0.0.0.0"]

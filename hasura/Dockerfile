FROM hasura/graphql-engine@sha256:488f3c873b24080cd1c07fae4161bad2329462149f9309cdbdc9724a28b976ee
COPY hasura/start.sh /kadran/start.sh
USER 1001
ENTRYPOINT ["/bin/sh","/kadran/start.sh"]
CMD ["sh","-c","exec \"${HGE_BINARY}\" serve"]

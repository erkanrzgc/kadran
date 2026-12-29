FROM langflowai/langflow@sha256:dc6cfd3439a5996644bfccc0a4ef6cc14c6a1006378a8ebb6a6b4d3353ae1f33
COPY langflow/start.sh /kadran/start.sh
USER 1000
ENTRYPOINT ["/bin/sh","/kadran/start.sh"]
CMD ["langflow","run"]

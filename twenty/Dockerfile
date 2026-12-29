FROM twentycrm/twenty@sha256:119adc033a41c2cc20e39e4f4110a970ab0e4a5d217f691667bedf9b62914bc9
COPY twenty/start.sh /kadran/start.sh
USER 1000
ENTRYPOINT ["/bin/sh","/kadran/start.sh","/app/entrypoint.sh"]
CMD ["node","dist/main"]

FROM metabase/metabase@sha256:6ffca715ac3f6ae28afe080f547f9dd9a64eb298026a335b899b09eda697f7ee
COPY metabase/start.sh /kadran/start.sh
USER 2000
ENTRYPOINT ["/bin/sh","/kadran/start.sh","/app/run_metabase.sh"]
CMD []

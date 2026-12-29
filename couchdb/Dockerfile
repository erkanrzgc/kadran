FROM couchdb@sha256:5f8a06dd9abc87a90bebd86aee882d402314d68ebc3149b916f82677d63ade8e
USER 0
RUN printf '[couchdb]\nsingle_node=true\n' > /opt/couchdb/etc/local.d/00-single.ini && chown -R 5984:5984 /opt/couchdb/etc
USER 5984

FROM quay.io/coreos/etcd@sha256:3397341272b9e0a6f44d7e3fc7c321c6efe6cbe82ce866b9b01d0c704bfc5bf3
USER 1000
ENTRYPOINT ["/usr/local/bin/etcd"]
CMD ["--data-dir=/data/etcd","--listen-client-urls=http://0.0.0.0:2379","--advertise-client-urls=http://etcd:2379"]

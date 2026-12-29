ARG BASE
FROM busybox@sha256:d08c8fa1bd2ff48a2e28bab531d5076edf66eed42730a526557206210ebe529c AS tools
FROM golang:1.26.12-alpine@sha256:4d2cf55d41880773be5cf6ad35fbdd53d3555d44e476a7892594482eac973bbe AS builder
COPY internal/appbackup/job/*.go /src/
RUN cd /src && CGO_ENABLED=0 GO111MODULE=off go build -trimpath -o /job .
FROM ${BASE}
COPY --from=tools /bin/busybox /kadran/busybox
COPY --from=builder /job /kadran/job
COPY deploy/appbackup/job.sh /kadran/job.sh
HEALTHCHECK NONE
ENTRYPOINT ["/kadran/busybox", "sh", "/kadran/job.sh"]

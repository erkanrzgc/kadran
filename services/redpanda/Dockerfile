FROM redpandadata/redpanda@sha256:ba4172f2ca0b196344b96a41e0ce557ddd3fab46523b0724df313ab87886ecdd
USER 101
CMD ["redpanda","start","--mode","dev-container","--smp","1","--memory","700M","--reserve-memory","0M","--kafka-addr","0.0.0.0:9092","--advertise-kafka-addr","redpanda:9092"]

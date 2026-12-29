FROM mongo@sha256:409c6c0c62512e19f2b24460e17d5114ed147d555ef4b782d72c902cb816c81c
USER 999
CMD ["mongod","--wiredTigerCacheSizeGB","0.25"]

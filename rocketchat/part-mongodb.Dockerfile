FROM mongo@sha256:409c6c0c62512e19f2b24460e17d5114ed147d555ef4b782d72c902cb816c81c
USER 999
ENTRYPOINT ["/bin/sh","-c"]
CMD ["mongod --replSet rs0 --bind_ip_all --wiredTigerCacheSizeGB 0.25 & until mongosh --quiet --eval 'try { rs.status().ok } catch (e) { rs.initiate({_id:\"rs0\",members:[{_id:0,host:\"mongodb:27017\"}]}).ok }'; do sleep 1; done; wait"]

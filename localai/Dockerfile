FROM localai/localai@sha256:f0f8ec6b36a5987277f6c063210f9d52dc08bc8896f124254b8fff00b7885c42
USER 0
RUN mkdir -p /configuration /models /backends /data /tmp/generated && chown -R 1000:1000 /configuration /models /backends /data /tmp/generated
USER 1000

FROM b3log/siyuan@sha256:c72ce56d873b854ccc7af6c5ada08796c8a926a830b0a6dae35a5c4f8bb28f9f
USER 0
RUN mkdir -p /home/siyuan && chown -R 1000:1000 /home/siyuan
USER 1000
ENTRYPOINT ["/opt/siyuan/kernel"]
CMD ["serve"]

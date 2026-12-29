FROM alpine@sha256:49340b346798875b5592e5d420241f2f9cfba5f47e62ebb1446a1b34734e898f
USER 0
RUN case "$(uname -m)" in x86_64) a=amd64 s=0e1f609158ed945f809f8a02ae012aa0427129c66ebb63c1aee76f2c0309373f;; aarch64) a=arm64 s=d22c66ceb67ca92b7d767f36d826e848a276bcfa3c197ead20bf87c42208984f;; *) exit 1;; esac; wget -qO /tmp/pb.zip https://github.com/pocketbase/pocketbase/releases/download/v0.40.6/pocketbase_0.40.6_linux_$a.zip && echo "$s  /tmp/pb.zip" | sha256sum -c - && unzip -q /tmp/pb.zip pocketbase -d /usr/local/bin && rm /tmp/pb.zip
COPY pocketbase/start.sh /kadran/start.sh
USER 1000
ENTRYPOINT ["/bin/sh","/kadran/start.sh","pocketbase"]
CMD ["serve","--http=0.0.0.0:8090","--dir=/pb_data"]

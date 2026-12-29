FROM ghcr.io/home-assistant/home-assistant@sha256:c3df3045f5b54ba0d889fe0f584284fb0c0feb249e2cfd93c1908e831d6cbfea
COPY home-assistant/start.sh /kadran/start.sh
USER 1000
ENTRYPOINT ["/bin/sh","/kadran/start.sh","python3","-m","homeassistant","--config","/config"]
CMD []

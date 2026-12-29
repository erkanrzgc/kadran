FROM superseriousbusiness/gotosocial@sha256:6bf55df3624400b791f33a18eceb4aa6405cefc1f2fdadd1b0092653fdc55aea
COPY gotosocial/start.sh /kadran/start.sh
USER 1000
ENTRYPOINT ["/bin/sh","/kadran/start.sh","/gotosocial/gotosocial","server","start"]
CMD []

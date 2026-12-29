FROM opensearchproject/opensearch@sha256:e4376b22e50c281676aba06a35eefcb28c6481d956ac751c71f2a4551eb4a108
USER 0
RUN echo 'discovery.type: single-node' >> /usr/share/opensearch/config/opensearch.yml
USER 1000

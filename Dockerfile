# The Fluyo API image: the static release binary, with the web app embedded, and nothing else.
# Built from dist/fluyo-linux-<arch> (make image, or the release workflow), which make build
# compiles after building the web app.
FROM scratch
ARG TARGETARCH
COPY dist/fluyo-linux-${TARGETARCH} /fluyo
USER 65532:65532
ENTRYPOINT ["/fluyo"]

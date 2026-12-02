# The Fluyo API image: the static release binary and nothing else.
# Built from dist/fluyo-linux-<arch> (make image, or the release workflow).
FROM scratch
ARG TARGETARCH
COPY dist/fluyo-linux-${TARGETARCH} /fluyo
USER 65532:65532
ENTRYPOINT ["/fluyo"]

# check=error=true
FROM golang:1.27-alpine@sha256:7d5cbf6833f7331dafd25a2e8b9673477f559759ff8ed4ca8efabe6795ad08db AS builder
ENV GOTOOLCHAIN=auto

ARG BUILD_VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download
COPY *.go ./
COPY internal/ internal/
COPY docs/ docs/
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=${BUILD_VERSION}" -o /forge-scout . \
    && mkdir -p /out/data
COPY LICENSE NOTICE ./
COPY scripts/collect-licenses.sh scripts/
RUN --mount=type=cache,target=/go/pkg/mod \
    sh scripts/collect-licenses.sh --name forge-scout .

FROM gcr.io/distroless/static-debian13:nonroot@sha256:aafe993665bf6200db38a02c11a9351e782a84b6a45e7f33b6695638c88e3931

COPY --chmod=755 --from=builder /forge-scout /forge-scout
# A named volume and a tmpfs take the mode of the folder they cover, so it is open to
# whatever user the container runs as. The folders forge-scout makes in it are closed.
COPY --chmod=1777 --from=builder /out/data /data
COPY --from=builder /out/usr/share/licenses /usr/share/licenses
USER 65532:65532
# HTTPS, health and metrics, and plain HTTP, which sends browsers on to HTTPS.
EXPOSE 29240 29241 29242
# `forge-scout health` gives up at 4 s with its reason, below the timeout.
HEALTHCHECK --interval=30s --timeout=5s --retries=3 --start-period=15s \
    CMD ["/forge-scout", "health"]
ENTRYPOINT ["/forge-scout"]

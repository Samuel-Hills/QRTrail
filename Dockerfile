# syntax=docker/dockerfile:1

# Build stage: a static binary (no cgo) built from the pinned Go toolchain.
FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/qrtrail ./cmd/qrtrail

# Runtime stage: minimal image, non-root user, data in a volume.
FROM alpine:3.21
RUN addgroup -S qrtrail && adduser -S -G qrtrail -h /var/lib/qrtrail qrtrail \
 && mkdir -p /var/lib/qrtrail && chown qrtrail:qrtrail /var/lib/qrtrail
COPY --from=build /out/qrtrail /usr/local/bin/qrtrail

ENV QRTRAIL_LISTEN=0.0.0.0:8080 \
    QRTRAIL_DATA_DIR=/var/lib/qrtrail
VOLUME ["/var/lib/qrtrail"]
USER qrtrail
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s \
  CMD wget -qO- http://127.0.0.1:8080/readyz >/dev/null || exit 1
ENTRYPOINT ["qrtrail"]
CMD ["serve"]

# syntax=docker/dockerfile:1

FROM docker.io/library/golang:1.27-alpine AS builder

RUN apk add --no-cache gcc musl-dev ca-certificates binutils

WORKDIR /src

# Download dependencies first so rebuilds stay fast when only app files change.
COPY go.mod go.sum ./
RUN go mod download

COPY cmd ./cmd
COPY internal ./internal

ARG BUILD_VERSION=dev

# Compile a single self-contained program with no external shared library requirements.
RUN CGO_ENABLED=1 go build \
      -trimpath \
      -tags "sqlite_fts5 sqlite_foreign_keys sqlite_json osusergo netgo" \
      -ldflags="-s -w -X github.com/DamiaPoquet/armarito/internal/api.Version=${BUILD_VERSION} -linkmode external -extldflags '-static'" \
      -o /out/armarito ./cmd/armarito \
    && ! readelf -d /out/armarito 2>/dev/null | grep -q 'NEEDED'

# Set up a non-root user and a writable /data folder for storing the database and uploads.
RUN mkdir -p /out/etc /out/data \
    && echo 'nonroot:x:65532:65532:Non-root user:/data:/sbin/nologin' > /out/etc/passwd \
    && echo 'nonroot:x:65532:' > /out/etc/group \
    && chmod 0750 /out/data

# Binary-only export target used by the release workflow to package standalone downloads.
FROM scratch AS binary
COPY --from=builder /out/armarito /armarito

# Home Assistant App image: reads /data/options.json, listens on the sidebar port (8099)
# and optional direct port (8080), and runs as root to match Home Assistant's /data mount.
FROM scratch AS ha-app

ARG BUILD_VERSION=dev

LABEL io.hass.name="Armarito" \
      io.hass.description="Keep track of your pantry, fridge, freezer, recipes, shopping lists, and meal plans." \
      io.hass.type="addon" \
      io.hass.version="${BUILD_VERSION}" \
      org.opencontainers.image.title="Armarito Home Assistant App" \
      org.opencontainers.image.description="Lightweight self-hosted pantry, recipe, shopping list, and meal planning app for Home Assistant" \
      org.opencontainers.image.source="https://github.com/DamiaPoquet/armarito" \
      org.opencontainers.image.version="${BUILD_VERSION}" \
      org.opencontainers.image.licenses="MIT"

COPY --from=builder /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=builder /out/data /data
COPY --from=builder /out/armarito /armarito

ENV ARMARITO_ADDR=0.0.0.0:8080 \
    ARMARITO_INGRESS_ADDR=0.0.0.0:8099 \
    ARMARITO_INGRESS_PROXY_IP=172.30.32.2 \
    ARMARITO_DATA_DIR=/data \
    ARMARITO_HA_OPTIONS=/data/options.json

WORKDIR /data
VOLUME ["/data"]
EXPOSE 8080 8099

HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
  CMD ["/armarito", "healthcheck", "--url", "http://127.0.0.1:8099/api/v1/healthz"]

ENTRYPOINT ["/armarito"]
CMD ["serve"]

# Standalone container image (default build target): hardened non-root user.
FROM scratch AS standalone

ARG BUILD_VERSION=dev

LABEL org.opencontainers.image.title="Armarito" \
      org.opencontainers.image.description="Lightweight self-hosted pantry, recipe, shopping list, and meal planning app" \
      org.opencontainers.image.source="https://github.com/DamiaPoquet/armarito" \
      org.opencontainers.image.version="${BUILD_VERSION}" \
      org.opencontainers.image.licenses="MIT"

COPY --from=builder /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=builder /out/etc/passwd /etc/passwd
COPY --from=builder /out/etc/group /etc/group
COPY --from=builder --chown=65532:65532 /out/data /data
COPY --from=builder /out/armarito /armarito

ENV ARMARITO_ADDR=0.0.0.0:8080 \
    ARMARITO_DATA_DIR=/data

WORKDIR /data
VOLUME ["/data"]
EXPOSE 8080
USER 65532:65532

HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
  CMD ["/armarito", "healthcheck"]

ENTRYPOINT ["/armarito"]
CMD ["serve"]

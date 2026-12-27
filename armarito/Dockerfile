# syntax=docker/dockerfile:1

# Standalone Home Assistant App build file (used when Home Assistant builds the app directly on-device).
# Pre-built multi-architecture images are built from the repository root Dockerfile (--target ha-app).

ARG BUILD_FROM=docker.io/library/golang:1.27-alpine
ARG BUILD_VERSION=dev
ARG BUILD_ARCH=amd64
ARG ARMARITO_REPO=https://github.com/DamiaPoquet/armarito.git
ARG ARMARITO_REF=main

FROM docker.io/library/golang:1.27-alpine AS builder

ARG BUILD_VERSION
ARG ARMARITO_REPO
ARG ARMARITO_REF

RUN apk add --no-cache git gcc musl-dev ca-certificates binutils

WORKDIR /src
RUN git clone --depth 1 --branch "${ARMARITO_REF}" "${ARMARITO_REPO}" . \
    && go mod download \
    && CGO_ENABLED=1 go build \
         -trimpath \
         -tags "sqlite_fts5 sqlite_foreign_keys sqlite_json osusergo netgo" \
         -ldflags="-s -w -X github.com/DamiaPoquet/armarito/internal/api.Version=${BUILD_VERSION} -linkmode external -extldflags '-static'" \
         -o /out/armarito ./cmd/armarito \
    && ! readelf -d /out/armarito 2>/dev/null | grep -q 'NEEDED' \
    && mkdir -p /out/data

FROM scratch

ARG BUILD_VERSION
ARG BUILD_ARCH

LABEL io.hass.name="Armarito" \
      io.hass.description="Keep track of your pantry, fridge, freezer, recipes, shopping lists, and meal plans." \
      io.hass.arch="${BUILD_ARCH}" \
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

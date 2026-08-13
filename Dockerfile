# syntax=docker/dockerfile:1

# Keep this Bun version in sync with .bun-version (used by the CI workflows).
FROM oven/bun:1.2.23-debian AS web-build
WORKDIR /src/web

COPY web/package.json web/bun.lock ./
RUN bun install --frozen-lockfile

COPY web/ ./
RUN bun run build

FROM golang:1.26.6-bookworm AS service-build
ARG TARGETOS=linux
ARG TARGETARCH=amd64
ARG VERSION=dev
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . ./
COPY --from=web-build /src/web/dist ./web/dist

RUN test "${TARGETOS}" = "linux" \
    && test "${TARGETARCH}" = "amd64" \
    && CGO_ENABLED=0 GOOS="${TARGETOS}" GOARCH="${TARGETARCH}" \
      go build -trimpath -buildvcs=false \
        -ldflags="-s -w -buildid= -X main.version=${VERSION}" \
        -o /out/gitviewer ./cmd/gitviewer

FROM debian:bookworm-slim AS runtime

RUN apt-get update \
    && apt-get install -y --no-install-recommends \
      busybox \
      ca-certificates \
      git \
      git-lfs \
      openssh-client \
      tini \
    && rm -rf /var/lib/apt/lists/* \
    && groupadd --gid 10001 gitviewer \
    && useradd --uid 10001 --gid 10001 --no-create-home \
      --home-dir /runtime-home --shell /usr/sbin/nologin gitviewer \
    && install -d -m 0755 /config /usr/share/gitviewer \
    && install -d -m 1777 /data /repos /runtime-home

ENV HOME=/runtime-home
WORKDIR /runtime-home

COPY --from=service-build /out/gitviewer /usr/local/bin/gitviewer
COPY config.docker.example.yaml /usr/share/gitviewer/config.example.yaml
RUN chmod a+rx /usr/local/bin/gitviewer \
    && chmod -R a+rX /usr/share/gitviewer \
    && test "$(stat -c '%a' /data)" = 1777 \
    && test "$(stat -c '%a' /repos)" = 1777 \
    && test "$(stat -c '%a' /runtime-home)" = 1777

USER 10001:10001
EXPOSE 8080

# Probe the in-container health endpoint. This assumes the default loopback
# listener on port 8080 (see config.docker.example.yaml); adjust if a different
# listen_address is configured. busybox is already installed in the runtime.
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD busybox wget -qO- http://127.0.0.1:8080/api/v1/health 2>/dev/null \
    | busybox grep -Fq '"status":"healthy"'

ENTRYPOINT ["/usr/bin/tini", "--", "/usr/local/bin/gitviewer"]
CMD ["--config", "/config/conf.yaml"]

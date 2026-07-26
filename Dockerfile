# syntax=docker/dockerfile:1

FROM oven/bun:1.2.23-debian AS web-build
WORKDIR /src/web

COPY web/package.json web/bun.lock ./
RUN bun install --frozen-lockfile

COPY web/ ./
RUN bun run build

FROM golang:1.26.5-bookworm AS service-build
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
    && useradd --uid 10001 --gid 10001 --create-home \
      --home-dir /home/gitviewer --shell /usr/sbin/nologin gitviewer \
    && install -d -o gitviewer -g gitviewer /config /data /repos

ENV HOME=/home/gitviewer
WORKDIR /home/gitviewer

COPY --from=service-build /out/gitviewer /usr/local/bin/gitviewer
COPY --chown=gitviewer:gitviewer config.docker.example.yaml \
  /usr/share/gitviewer/config.example.yaml
RUN chmod 0644 /usr/share/gitviewer/config.example.yaml

USER 10001:10001
EXPOSE 8080

ENTRYPOINT ["/usr/bin/tini", "--", "/usr/local/bin/gitviewer"]
CMD ["--config", "/config/conf.yaml"]

ARG GO_VERSION=1.27
ARG ALPINE_VERSION=3.25

FROM --platform=$BUILDPLATFORM golang:${GO_VERSION}-alpine${ALPINE_VERSION} AS builder

ARG TARGETOS TARGETARCH VERSION=dev

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath \
    -ldflags="-s -w -X github.com/kmagameguy/podgrab/internal/web.Version=$VERSION" \
    -o /out/app .

FROM alpine:${ALPINE_VERSION}

LABEL org.opencontainers.image.source="https://github.com/kmagameguy/podgrab"

RUN apk add --no-cache ca-certificates tzdata su-exec && \
    mkdir -p /config /assets

ENV CONFIG=/config
ENV DATA=/assets

WORKDIR /api

COPY --from=builder /out/app .
COPY client ./client
COPY webassets ./webassets
COPY --chmod=755 docker-entrypoint.sh /usr/local/bin/

VOLUME ["/config", "/assets"]

EXPOSE 8080

HEALTHCHECK --start-period=30s CMD wget -qO /dev/null "http://127.0.0.1:${PORT:-8080}/healthz" || exit 1

# The entrypoint just takes care of some hosekeeping:
# 1. starts as root
# 2. fixes ownership of thing like the db and directories
# 3.Runs the app as the specified (or default) PUID:PGID
# 4. Drops root
ENTRYPOINT ["docker-entrypoint.sh"]
CMD ["./app"]

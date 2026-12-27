ARG GO_VERSION=1.27
ARG ALPINE_VERSION=3.25

# Compile on the build machine's own architecture and cross-compile, not under QEMU.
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

RUN apk add --no-cache ca-certificates tzdata && \
    mkdir -p /config /assets && \
    chown 998:100 /config /assets

ENV CONFIG=/config
ENV DATA=/assets

WORKDIR /api

COPY --from=builder /out/app .
COPY client ./client
COPY webassets ./webassets

USER 998:100

VOLUME ["/config", "/assets"]

EXPOSE 8080

HEALTHCHECK --start-period=30s CMD wget -qO /dev/null "http://127.0.0.1:${PORT:-8080}/healthz" || exit 1

ENTRYPOINT ["./app"]

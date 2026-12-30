# syntax=docker/dockerfile:1
FROM golang:1.24-alpine AS builder

WORKDIR /src
RUN apk add --no-cache ca-certificates tzdata

COPY go.mod go.sum ./
RUN go mod download

COPY . .
ARG TARGETOS=linux
ARG TARGETARCH
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build -trimpath -ldflags="-s -w" -o /out/hcuk-pool ./cmd/hcuk-pool

FROM alpine:3.21

RUN apk add --no-cache ca-certificates tzdata &&     adduser -D -u 1000 hcuk &&     mkdir -p /data && chown hcuk:hcuk /data

COPY --from=builder /out/hcuk-pool /usr/local/bin/hcuk-pool

USER hcuk
WORKDIR /data
VOLUME ["/data"]

ARG DEFAULT_COIN=btc
ENV HCUK_COIN=${DEFAULT_COIN}
EXPOSE 4330 4331 4333 4335 4336 4337 4340 4341 4343 4345 4346 4347 4350 4351 4353 4355 4356 4357

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3   CMD wget -qO- "http://127.0.0.1:${HCUK_WEB_PORT:-4330}/api/health" || exit 1

ENTRYPOINT ["/usr/local/bin/hcuk-pool"]

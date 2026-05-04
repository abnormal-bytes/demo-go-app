FROM golang:1.26.2-alpine@sha256:f85330846cde1e57ca9ec309382da3b8e6ae3ab943d2739500e08c86393a21b1 AS base

WORKDIR /src

ENV GOCACHE=/tmp/go-build
ENV GOTOOLCHAIN=go1.26.2

RUN apk add --no-cache ca-certificates make

FROM base AS deps
COPY go.mod go.sum ./
RUN go mod download
RUN go install github.com/a-h/templ/cmd/templ@v0.3.1001

FROM deps AS source
COPY . .

FROM source AS generated
RUN make generate

FROM generated AS test
RUN make test

FROM generated AS verify
RUN make verify

FROM generated AS build-artifact
RUN mkdir -p /out
ARG TARGETOS=linux
ARG TARGETARCH=amd64
ARG SOURCE_DATE_EPOCH=0
ENV SOURCE_DATE_EPOCH=$SOURCE_DATE_EPOCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -buildvcs=false -ldflags="-s -w -buildid=" -o /out/web ./cmd/web

FROM alpine:3.22@sha256:310c62b5e7ca5b08167e4384c68db0fd2905dd9c7493756d356e893909057601 AS runtime

WORKDIR /app

ARG VERSION=dev
ARG VCS_REF=unknown
ARG BUILD_DATE=unknown

RUN apk add --no-cache ca-certificates \
	&& addgroup -S app \
	&& adduser -S -G app app

LABEL org.opencontainers.image.title="demo-go-app" \
	org.opencontainers.image.version="$VERSION" \
	org.opencontainers.image.revision="$VCS_REF" \
	org.opencontainers.image.created="$BUILD_DATE"

COPY --from=build-artifact /out/web ./web
COPY --from=build-artifact /src/internal/ui ./internal/ui

USER app

EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=3s --start-period=10s --retries=3 CMD wget -qO- http://127.0.0.1:8080/ >/dev/null 2>&1 || exit 1

ENTRYPOINT ["./web"]

FROM runtime AS debug
USER root
RUN apk add --no-cache bind-tools busybox-extras curl
USER app

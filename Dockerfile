FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS base

WORKDIR /src

ENV GOCACHE=/tmp/go-build
ENV GOTOOLCHAIN=go1.27.5

RUN apk add --no-cache ca-certificates make

FROM base AS deps
COPY go.mod go.sum ./
RUN go mod download
RUN go install github.com/a-h/templ/cmd/templ@v0.3.1118

FROM deps AS source
COPY . .

FROM source AS generated
RUN make generate

# The race detector needs cgo, hence a C toolchain in the test stages only.
FROM generated AS test
RUN apk add --no-cache gcc musl-dev
RUN make test

FROM generated AS verify
RUN apk add --no-cache gcc musl-dev
RUN make verify

FROM generated AS build-artifact
RUN mkdir -p /out
ARG TARGETOS=linux
ARG TARGETARCH=amd64
ARG VERSION=0.0.0-dev
ARG VCS_REF=unknown
ARG BUILD_DATE=unknown
ARG BUILD_TARGETS="./cmd/web"
# >>> postgres
ARG BUILD_TARGETS="./cmd/web ./cmd/migrate"
# <<< postgres
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -buildvcs=false \
	-ldflags="-s -w -buildid= -X github.com/abnormal-bytes/demo-go-app/internal/version.Version=${VERSION} -X github.com/abnormal-bytes/demo-go-app/internal/version.Commit=${VCS_REF} -X github.com/abnormal-bytes/demo-go-app/internal/version.BuildTime=${BUILD_DATE}" \
	-o /out/ ${BUILD_TARGETS}

FROM alpine:3.25@sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e AS runtime

ARG VERSION=0.0.0-dev
ARG VCS_REF=unknown
ARG BUILD_DATE=unknown

# A numeric UID lets Kubernetes verify runAsNonRoot; a user name cannot be verified.
# `apk upgrade` picks up OS fixes newer than the pinned base image's digest.
RUN apk upgrade --no-cache \
	&& apk add --no-cache ca-certificates \
	&& addgroup -S -g 10001 app \
	&& adduser -S -u 10001 -G app app

LABEL org.opencontainers.image.title="demo-go-app" \
	org.opencontainers.image.version="$VERSION" \
	org.opencontainers.image.revision="$VCS_REF" \
	org.opencontainers.image.created="$BUILD_DATE"

# Templates and static assets are compiled into the binary.
COPY --from=build-artifact /out/web /app/web
# >>> postgres
# Applies the embedded migrations; the chart runs it as a pre-upgrade Job.
COPY --from=build-artifact /out/migrate /app/migrate
# <<< postgres

USER 10001:10001

EXPOSE 8080 8081

# Docker-only convenience; Kubernetes uses the probes in the Helm chart.
HEALTHCHECK --interval=30s --timeout=3s --start-period=10s --retries=3 \
	CMD wget -qO- "http://127.0.0.1:${META_PORT:-8081}/healthz" >/dev/null 2>&1 || exit 1

ENTRYPOINT ["/app/web"]

FROM runtime AS debug
USER root
RUN apk add --no-cache bind-tools busybox-extras curl
USER 10001:10001

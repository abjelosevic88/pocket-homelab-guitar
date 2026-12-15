# syntax=docker/dockerfile:1.7
# ---------- 1. build the web UI ----------
FROM --platform=$BUILDPLATFORM node:22-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json* ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run build
ADD --checksum=sha256:5b85b6c2c61d10b2b91cddd41efcce7b25cd31c8271d511c73afafbef20b6fa3 https://ftp.osuosl.org/pub/musescore/soundfont/MuseScore_General/MuseScore_General.sf3 ./dist/assets/musescore-5b85b6c2.sf3
ADD --checksum=sha256:5ad8d737e13c7f01f5b9674872a82a92b4ba253603e8ed14b9db12293550b4b9 https://ftp.osuosl.org/pub/musescore/soundfont/MuseScore_General/MuseScore_General_License.md ./dist/assets/musescore-5ad8d737.txt

# ---------- 2. build the Go binary ----------
FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS build
ARG TARGETOS TARGETARCH VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
COPY third_party/pocket-core ./third_party/pocket-core
RUN cd third_party/pocket-core && sha256sum -c SHA256SUMS
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
COPY --from=web /src/web/dist ./web/dist
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/pocket-guitar ./cmd/pocket-guitar

# ---------- 3. runtime ----------
FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata curl \
 && addgroup -g 1000 app && adduser -u 1000 -G app -D -h /data app
COPY --from=build /out/pocket-guitar /usr/local/bin/pocket-guitar
ENV DATA_DIR=/data PORT=8080 HOST=0.0.0.0
VOLUME ["/data"]
EXPOSE 8080
USER app
WORKDIR /data
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 CMD curl -fsS http://localhost:8080/healthz || exit 1
LABEL org.opencontainers.image.title="Pocket Guitar" \
      org.opencontainers.image.description="Your guitar tabs and practice: a tab player for Guitar Pro, MusicXML and alphaTex with playback, loops, a speed trainer, a live fretboard and the original recording; a library fed from Pocket Files folders; a practice log with streaks; a tuner and a metronome." \
      org.opencontainers.image.source="https://github.com/abjelosevic88/pocket-homelab-guitar" \
      org.opencontainers.image.licenses="MIT"
ENTRYPOINT ["pocket-guitar"]

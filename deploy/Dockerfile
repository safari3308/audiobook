# Hosting image. Build from the repository root:
#   podman build --platform linux/arm64 -f deploy/Dockerfile -t ghcr.io/safari3308/audiobook:latest .
# (or run `make image`). The binary is static (CGO_ENABLED=0) and embeds the web app.

FROM --platform=$BUILDPLATFORM node:24-alpine AS web
WORKDIR /src/web
RUN npm install --global pnpm@12.29.0
COPY web/package.json web/pnpm-lock.yaml web/pnpm-workspace.yaml ./
RUN pnpm install --frozen-lockfile
COPY web/ ./
RUN pnpm run build

FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS go
ARG TARGETOS TARGETARCH
ARG VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/dist ./web/dist
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w -X github.com/safari3308/audiobook/internal/version.Version=${VERSION}" -o /out/audiobook-hosting ./cmd/audiobook-hosting

FROM alpine:3.22
LABEL org.opencontainers.image.source="https://github.com/safari3308/audiobook"
# ca-certificates: sign-in, object storage and dictionary calls use TLS. sqlite: online backups of app.db.
RUN apk add --no-cache ca-certificates sqlite && adduser -D -H -u 10001 audiobook && mkdir /data && chown 10001:10001 /data
COPY --from=go /out/audiobook-hosting /usr/local/bin/audiobook-hosting
RUN ln -s audiobook-hosting /usr/local/bin/audiobook
USER 10001:10001
ENV AUDIOBOOK_ADDR=0.0.0.0:8690 AUDIOBOOK_DATA_DIR=/data
EXPOSE 8690
VOLUME /data
ENTRYPOINT ["/usr/local/bin/audiobook-hosting"]

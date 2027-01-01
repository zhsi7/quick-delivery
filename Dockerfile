FROM --platform=$BUILDPLATFORM node:24-bookworm-slim AS frontend
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --ignore-scripts --no-audit --no-fund
COPY web/index.html web/content.json web/tsconfig.json web/vite.config.ts ./
COPY web/src/ ./src/
COPY web/public/ ./public/
RUN npm run build
# Preserve upstream notices separately from the web root.
RUN --network=none <<'SH'
set -eu
for lib in dijkstrajs framer-motion motion motion-dom motion-utils qrcode; do
    dir="node_modules/$lib"
    license=$(find "$dir" -maxdepth 1 -type f -iname 'license*' -print -quit)
    test -n "$license"
    printf '\n--- %s ---\n' "$lib"
    cat "$license"
    printf '\n'
done > /web-notices.txt
SH

FROM --platform=$BUILDPLATFORM golang:1.26-bookworm AS backend
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download && go mod verify
COPY server/*.go ./server/
COPY web/*.go web/content.json ./web/
COPY --from=frontend /src/web/dist ./web/dist
ENV CGO_ENABLED=0
RUN --mount=type=cache,target=/root/.cache/go-build go test -tags bundled ./...
ARG TARGETARCH
RUN --mount=type=cache,target=/root/.cache/go-build GOOS=linux GOARCH="$TARGETARCH" go build -tags bundled -trimpath -buildvcs=false -ldflags="-s -w" -o /out/server ./server

RUN --network=none <<'SH'
set -eu
GOOS=linux GOARCH="$TARGETARCH" go list -deps -tags bundled -f '{{if .Module}}{{if not .Module.Main}}{{.Module.Path}} {{.Module.Dir}}{{end}}{{end}}' ./server > /tmp/modules
sort -u /tmp/modules > /tmp/modules.sorted
cat /usr/local/go/LICENSE > /out/go-notices.txt
while read -r name dir; do
    [ -n "$name" ] || continue
    test -f "$dir/LICENSE" || test -f "$dir/LICENSE.txt"
    for notice in "$dir"/LICENSE*; do
        [ -f "$notice" ] || continue
        [ "$(basename "$notice")" != "LICENSE-LOGO" ] || continue
        printf '\n--- %s / %s ---\n' "$name" "$(basename "$notice")"
        cat "$notice"
        printf '\n'
    done
done < /tmp/modules.sorted >> /out/go-notices.txt
SH

RUN mkdir -p /out/data/state /out/data/relay && chmod 0700 /out/data /out/data/state /out/data/relay

FROM scratch
COPY --from=backend --chown=10001:10001 /out/data /data
VOLUME ["/data/state", "/data/relay"]
WORKDIR /app
COPY LICENSE /usr/share/licenses/LICENSE
COPY --from=frontend /web-notices.txt /usr/share/licenses/web-notices.txt
COPY --from=backend /out/go-notices.txt /usr/share/licenses/go-notices.txt
COPY --from=backend /out/server /app/server
LABEL org.opencontainers.image.licenses="MIT" \
      org.opencontainers.image.source="https://github.com/zhsi7/quick-delivery" \
      org.opencontainers.image.title="Quick Delivery" \
      org.opencontainers.image.version="1.11.0" \
      org.opencontainers.image.description="Guest file transfers, private chat and WebRTC audio and video calls"
ENV APP_PORT=18088 APP_DATA_PERMISSIONS=private APP_DATA=/data APP_LISTEN=:8080 GOMEMLIMIT=160MiB
USER 10001:10001
EXPOSE 8080/tcp
HEALTHCHECK --interval=20s --timeout=5s --start-period=8s CMD ["/app/server", "healthcheck"]
ENTRYPOINT ["/app/server"]

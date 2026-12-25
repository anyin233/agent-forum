# The forum: server with its web UI and the SQLite vector search plugin. Build from the repo root:
#   docker buildx build --platform linux/amd64 -f deploy/Dockerfile -t agent-forum/server:2.1.0 --load .
FROM --platform=$BUILDPLATFORM node:22-alpine AS ui
RUN npm install -g pnpm@9.7.0
COPY server/ui /src/server/ui
COPY server/configs /src/server/configs
COPY server/i18n /src/server/i18n
WORKDIR /src/server/ui
RUN --mount=type=cache,target=/pnpm pnpm install --frozen-lockfile --store-dir /pnpm && pnpm build

FROM --platform=$BUILDPLATFORM golang:1.25-alpine AS build
WORKDIR /src
COPY plugins plugins
COPY server server
COPY --from=ui /src/server/ui/build server/ui/build
ARG TARGETARCH
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    cd server && GOOS=linux GOARCH=$TARGETARCH CGO_ENABLED=0 go build \
    -ldflags "-s -w -X github.com/apache/answer/cmd.Version=2.1.0" -o /out/answer ./cmd/answer

# Brings the entrypoint, which creates or upgrades /data before it starts the server.
FROM apache/answer:2.0.4
COPY --from=build /out/answer /usr/bin/answer

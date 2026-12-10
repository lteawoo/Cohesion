# syntax=docker/dockerfile:1

FROM --platform=$BUILDPLATFORM node:24-bookworm-slim AS web
WORKDIR /src
RUN npm install --global pnpm@10.24.0
COPY package.json pnpm-lock.yaml pnpm-workspace.yaml ./
COPY apps/frontend/package.json apps/frontend/
COPY apps/backend/package.json apps/backend/
RUN pnpm install --frozen-lockfile
COPY apps/frontend/ apps/frontend/
COPY apps/backend/scripts/prepare-web-dist.js apps/backend/scripts/
RUN pnpm --dir apps/frontend build \
    && cd apps/backend && node scripts/prepare-web-dist.js

FROM --platform=$BUILDPLATFORM golang:1.25.7-bookworm AS build
ARG TARGETOS TARGETARCH
ARG COHESION_VERSION=dev
WORKDIR /src/apps/backend
COPY apps/backend/go.mod apps/backend/go.sum ./
RUN go mod download
COPY apps/backend/ ./
COPY --from=web /src/apps/backend/dist/web ./dist/web
RUN CGO_ENABLED=0 GOOS="$TARGETOS" GOARCH="$TARGETARCH" go build \
    -tags production -trimpath \
    -ldflags "-s -w -X main.goEnv=production -X main.appVersion=${COHESION_VERSION}" \
    -o /out/cohesion .

FROM debian:trixie-slim
ARG COHESION_UID=1000
ARG COHESION_GID=1000
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates curl ffmpeg fontconfig fonts-noto-cjk \
    && rm -rf /var/lib/apt/lists/* \
    && groupadd --gid "$COHESION_GID" cohesion \
    && useradd --uid "$COHESION_UID" --gid cohesion --home-dir /var/lib/cohesion --no-create-home cohesion \
    && install -d -m 0700 -o cohesion -g cohesion /var/lib/cohesion /run/cohesion \
    && install -d -m 0755 /shares

COPY --from=build /out/cohesion /usr/local/bin/cohesion
COPY LICENSE packaging/licenses/PDF-RENDERER.txt /usr/share/doc/cohesion/

ENV COHESION_STATE_ROOT=/var/lib/cohesion \
    COHESION_RUNTIME_ROOT=/run/cohesion \
    COHESION_INSTALL_CHANNEL=docker
WORKDIR /var/lib/cohesion
USER cohesion
EXPOSE 3000
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s \
    CMD curl --fail --silent http://127.0.0.1:3000/api/health || exit 1
ENTRYPOINT ["/usr/local/bin/cohesion"]

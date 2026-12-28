# The web shell with every module UI compiled in, served by nginx.
# Runs on the builder's own platform: the bundle is static, and node under QEMU crashes (SIGILL) at random.
FROM --platform=$BUILDPLATFORM node:24-alpine AS build
RUN corepack enable
WORKDIR /src
COPY . .
RUN pnpm install --frozen-lockfile --filter "@knowcel/web..." && pnpm --filter @knowcel/web build

FROM nginx:1.31-alpine
COPY deploy/docker/web/nginx.conf /etc/nginx/conf.d/default.conf
RUN apk add --no-cache jq
COPY deploy/docker/web/40-runtime-config.sh /docker-entrypoint.d/40-runtime-config.sh
COPY deploy/docker/web/branding.sh /usr/local/lib/branding.sh
COPY --from=build /src/apps/web/dist /usr/share/nginx/html
# The release version, logged at startup by 40-runtime-config.sh; "dev" for local builds.
ARG KNOWCEL_VERSION=dev
ENV KNOWCEL_VERSION=${KNOWCEL_VERSION}
LABEL org.opencontainers.image.version=${KNOWCEL_VERSION}

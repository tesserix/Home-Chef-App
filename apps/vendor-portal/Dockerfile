# HomeChef vendor-portal SPA Dockerfile.
# Build stage uses tesserix Node 26.15.0, runtime uses
# tesserix base-nginx-spa.
#
# NOTE: Build from monorepo root with: docker build -f apps/vendor-portal/Dockerfile .

# ─── builder ───────────────────────────────────────────────────────────
FROM node:26.15.0-alpine@sha256:86e5f875d14818ce8131f24a3e8936c20694140045b8f03b645e60534852424e AS builder
USER 0:0
WORKDIR /app
RUN apk add --no-cache libc6-compat && npm install --global pnpm@12.29.0

COPY pnpm-lock.yaml pnpm-workspace.yaml package.json .npmrc ./
# The pnpm-workspace.yaml declares patchedDependencies (@tesserix/native);
# pnpm reads it on every install and fails if the patch file is missing, even
# though this app never imports that package. Mirrors apps/web-landing.
COPY patches ./patches
COPY apps/vendor-portal/package.json ./apps/vendor-portal/
COPY apps/vendor-portal/.npmrc ./apps/vendor-portal/

RUN --mount=type=secret,id=npm_token \
    NPM_TOKEN=$(cat /run/secrets/npm_token) && \
    echo "//npm.pkg.github.com/:_authToken=${NPM_TOKEN}" >> .npmrc && \
    pnpm install --frozen-lockfile --filter @homechef/vendor-portal... && \
    sed -i '/_authToken/d' .npmrc

COPY packages/chef-assist ./packages/chef-assist
COPY apps/vendor-portal ./apps/vendor-portal
COPY packages/web-analytics ./packages/web-analytics
WORKDIR /app/apps/vendor-portal

ARG VITE_API_URL
ARG VITE_BFF_URL=
ARG VITE_GIP_API_KEY
ARG VITE_GIP_PROJECT_ID
ARG VITE_GIP_AUTH_DOMAIN
ARG VITE_GIP_TENANT_ID
ARG VITE_GOOGLE_CLIENT_ID
ARG GIT_COMMIT
ARG GIT_BRANCH
ARG BUILD_DATE
ARG VERSION
ENV VITE_API_URL=$VITE_API_URL \
    VITE_BFF_URL=$VITE_BFF_URL \
    VITE_GIP_API_KEY=$VITE_GIP_API_KEY \
    VITE_GIP_PROJECT_ID=$VITE_GIP_PROJECT_ID \
    VITE_GIP_AUTH_DOMAIN=$VITE_GIP_AUTH_DOMAIN \
    VITE_GIP_TENANT_ID=$VITE_GIP_TENANT_ID \
    VITE_GOOGLE_CLIENT_ID=$VITE_GOOGLE_CLIENT_ID \
    VITE_GIT_COMMIT=$GIT_COMMIT \
    VITE_BUILD_DATE=$BUILD_DATE \
    VITE_VERSION=$VERSION

RUN pnpm build

# ─── runtime ───────────────────────────────────────────────────────────
FROM ghcr.io/tesserix/base-nginx-spa:latest AS runtime

COPY apps/vendor-portal/nginx.conf /etc/nginx/templates/default.conf.template
# OTTO_URL: shared Otto in support-platform (cross-namespace svc DNS).
# OTTO_INTERNAL_AUTH: empty by default; populated from a K8s Secret at deploy
# time. envsubst on /etc/nginx/templates fills both into the /api/otto proxy,
# so the secret never reaches the browser bundle.
ENV API_URL=http://localhost:8080 \
    OTTO_URL=http://support-platform-otto.support-platform.svc.cluster.local:8089 \
    OTTO_INTERNAL_AUTH=

COPY --from=builder --chown=10001:10001 /app/apps/vendor-portal/dist /usr/share/nginx/html

EXPOSE 80
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
  CMD wget --no-verbose --tries=1 --spider http://localhost/health || exit 1

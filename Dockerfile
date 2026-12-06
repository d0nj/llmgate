# syntax=docker/dockerfile:1

FROM golang:1.26-alpine AS go

FROM node:26-alpine AS build
COPY --from=go /usr/local/go /usr/local/go
ENV PATH="/usr/local/go/bin:${PATH}" \
    CGO_ENABLED=0 \
    NEXT_TELEMETRY_DISABLED=1

ARG APP_VERSION=""
ENV NEXT_PUBLIC_APP_VERSION=${APP_VERSION}

WORKDIR /app

RUN apk add --no-cache python3 make g++ libc6-compat

COPY package.json package-lock.json ./
RUN npm ci

COPY . .
RUN go mod download \
    && npm run build \
    && rm -rf .next/standalone/node_modules/@img \
              .next/standalone/node_modules/sharp \
              .next/standalone/node_modules/better-sqlite3/prebuilds/darwin-x64.node \
              .next/standalone/node_modules/better-sqlite3/prebuilds/win32-x64.node \
              .next/standalone/node_modules/better-sqlite3/prebuilds/linux-x64.node \
              .next/standalone/node_modules/@next/swc-linux-x64-gnu

FROM node:26-alpine AS runtime
ENV NODE_ENV=production \
    NEXT_TELEMETRY_DISABLED=1 \
    PORT=20127 \
    HOSTNAME=0.0.0.0 \
    GATEWAY_DB=/data/llmgate.db \
    GATEWAY_INTERNAL_URL=http://127.0.0.1:20127

WORKDIR /app

COPY --from=build --chown=node:node /app/.next/standalone ./
COPY --from=build --chown=node:node /app/drizzle ./drizzle

RUN mkdir -p /data \
    && chown node:node /data

USER node
EXPOSE 20127
VOLUME ["/data"]

HEALTHCHECK --interval=30s --timeout=5s --start-period=20s --retries=3 \
  CMD ["node", "-e", "fetch('http://127.0.0.1:20127/health').then(r=>process.exit(r.ok?0:1)).catch(()=>process.exit(1))"]

CMD ["node", "server.js"]

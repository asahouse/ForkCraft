# syntax=docker/dockerfile:1

FROM node:20-alpine

ENV PLAYWRIGHT_SKIP_BROWSER_DOWNLOAD=1 \
    CHROMIUM_PATH=/usr/bin/chromium-browser \
    PORT=8095 \
    NODE_ENV=production

RUN apk add --no-cache chromium nss freetype harfbuzz ca-certificates ttf-freefont \
    && (apk add --no-cache font-noto-cjk || apk add --no-cache ttf-dejavu || true)

WORKDIR /app

COPY package.json ./
RUN npm install --omit=dev --no-audit --no-fund && npm cache clean --force

COPY server.mjs ./

# node:20-alpine ships an unprivileged "node" user (uid 1000).
USER node

EXPOSE 8095

CMD ["node", "server.mjs"]

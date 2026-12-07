# Build the SPA, then serve it (and proxy /api) with Caddy. Build context: repository root.
FROM node:22-alpine AS build
WORKDIR /app
COPY services/hrms-web/package.json services/hrms-web/package-lock.json ./
RUN npm ci
COPY services/hrms-web/ ./
RUN npm run build

FROM caddy:2-alpine
COPY deploy/Caddyfile /etc/caddy/Caddyfile
COPY --from=build /app/dist /srv
EXPOSE 80 443

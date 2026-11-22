# Stage 1: Build TypeScript / React + Vite frontend
FROM node:22-alpine AS frontend-builder
WORKDIR /src/frontend
COPY frontend/package*.json ./
RUN npm ci || npm install
COPY frontend/ ./
RUN npm run build

# Stage 2: Build pure-Go backend (modernc.org/sqlite requires no CGO)
FROM golang:1.24-bookworm AS backend-builder
WORKDIR /src/backend
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/wowthing-simc ./cmd/server

# Stage 3: Runtime image based on official SimulationCraft image
FROM simulationcraftorg/simc:latest
WORKDIR /app/SimulationCraft

# Ensure TLS root certificates are present for HTTPS calls to wowthing.org / raider.io / battle.net
COPY --from=backend-builder /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=backend-builder /out/wowthing-simc /usr/local/bin/wowthing-simc
COPY --from=frontend-builder /src/frontend/dist /srv/static

RUN mkdir -p /data

ENV LISTEN_ADDR="0.0.0.0:8080" \
    DB_PATH="/data/wowthing-simc.db" \
    STATIC_DIR="/srv/static" \
    SIMC_BIN="/app/SimulationCraft/simc"

EXPOSE 8080

HEALTHCHECK --interval=15s --timeout=5s --start-period=10s --retries=3 \
  CMD ["/usr/local/bin/wowthing-simc", "-healthcheck"]

ENTRYPOINT ["/usr/local/bin/wowthing-simc"]


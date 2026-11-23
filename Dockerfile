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

# Stage 3: Bundle Questionably Epic Live (healer optimization engine) into a standalone Node.js runner
FROM node:22-alpine AS qe-builder
RUN apk add --no-cache git
RUN git clone --depth 1 --branch dev https://github.com/Voulk/QuestionablyEpic.git /src/qe
WORKDIR /src/qe-runner
COPY qe-runner/package.json ./
RUN npm install
COPY qe-runner/runner.ts qe-runner/build.mjs ./
RUN mkdir -p /out && QE_SRC_DIR=/src/qe/src OUT_FILE=/out/qe-runner.cjs node build.mjs

# Stage 4: Runtime image based on official SimulationCraft image (Alpine Linux)
FROM simulationcraftorg/simc:latest
WORKDIR /app/SimulationCraft

# Install Alpine-native Node.js for the bundled QE Live healing engine
RUN apk add --no-cache nodejs

# Ensure TLS root certificates are present for HTTPS calls to wowthing.org / raider.io / battle.net
COPY --from=backend-builder /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=backend-builder /out/wowthing-simc /usr/local/bin/wowthing-simc
COPY --from=frontend-builder /src/frontend/dist /srv/static
COPY --from=qe-builder /out/qe-runner.cjs /usr/local/lib/wowthing-simc/qe-runner.cjs

RUN mkdir -p /data

ENV LISTEN_ADDR="0.0.0.0:8080" \
    DB_PATH="/data/wowthing-simc.db" \
    STATIC_DIR="/srv/static" \
    SIMC_BIN="/app/SimulationCraft/simc" \
    NODE_BIN="/usr/bin/node" \
    QE_RUNNER_SCRIPT="/usr/local/lib/wowthing-simc/qe-runner.cjs"

EXPOSE 8080

HEALTHCHECK --interval=15s --timeout=5s --start-period=10s --retries=3 \
  CMD ["/usr/local/bin/wowthing-simc", "-healthcheck"]

ENTRYPOINT ["/usr/local/bin/wowthing-simc"]


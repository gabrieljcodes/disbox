# ─── Stage 1: Build Frontend (TypeScript + Vite) ───
FROM node:20-alpine AS frontend-builder

WORKDIR /app

COPY package.json package-lock.json ./
RUN npm ci

COPY tsconfig.json vite.config.ts ./
COPY public/ ./public/
COPY src/ ./src/

RUN npm run build

# ─── Stage 2: Build Go Backend (Pure-Go SQLite, CGO_ENABLED=0) ───
FROM golang:1.26-alpine AS go-builder

WORKDIR /app

RUN apk add --no-cache git

COPY go.mod go.sum ./
RUN go mod download

COPY . .
COPY --from=frontend-builder /app/proxy/dist ./proxy/dist

ARG VERSION=dev
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w -X relais/version.Version=${VERSION}" -o relais .

# ─── Stage 3: Minimal Production Runtime ───
FROM alpine:3.21

RUN apk --no-cache add ca-certificates tzdata

WORKDIR /app

COPY --from=go-builder /app/relais /app/relais
RUN mkdir -p /app/data && chown -R 65534:65534 /app/data

USER 65534:65534

EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD wget -qO- http://127.0.0.1:8080/api/v1/relay/status >/dev/null || exit 1

CMD ["/app/relais"]

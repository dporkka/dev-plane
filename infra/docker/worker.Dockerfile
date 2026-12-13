# AI Dev Control Plane -- Worker Service Dockerfile
# ==================================================
# Multi-stage build for the Go background worker.
#
# Build:
#   docker build -f infra/docker/worker.Dockerfile -t aicp-worker .
# Run:
#   docker run --env-file .env aicp-worker

# ------------------------------------------------------------------------------
# Stage 1: Build
# ------------------------------------------------------------------------------
FROM docker.io/library/golang:1.26.8-alpine AS builder
ENV GOTOOLCHAIN=local

# Workspace includes every checked-in Go module, including the API package
# imported by the worker. Do not copy the ignored local go.work.sum or bin.
RUN apk add --no-cache git ca-certificates tzdata build-base
WORKDIR /build
COPY go.work ./
COPY apps/ ./apps/
COPY packages/ ./packages/
COPY infra/networking/ ./infra/networking/

# Compile the package, not just main.go. SQLite requires cgo; the Alpine
# runtime below supplies the same libc family. Do not rewrite module pins.
RUN mkdir -p /out && CGO_ENABLED=1 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/worker ./apps/worker/cmd/worker

# ------------------------------------------------------------------------------
# Stage 2: Runtime
# ------------------------------------------------------------------------------
FROM docker.io/library/alpine:latest

# Install runtime dependencies
RUN apk --no-cache add ca-certificates curl

# Create non-root user
RUN addgroup -g 1000 -S aicp && \
    adduser -u 1000 -S aicp -G aicp

# Set working directory
WORKDIR /app

# Copy binary from builder
COPY --from=builder /out/worker ./worker

# Change ownership to non-root user
RUN chown -R aicp:aicp /app

# Switch to non-root user
USER aicp

# Expose worker health port (default 8081; override via WORKER_HEALTH_PORT)
EXPOSE 8081

# Health check (workers expose a minimal health endpoint)
HEALTHCHECK --interval=60s --timeout=5s --start-period=10s --retries=3 \
    CMD wget --no-verbose --tries=1 --spider http://localhost:8081/health || exit 1

# Run the worker
ENTRYPOINT ["./worker"]

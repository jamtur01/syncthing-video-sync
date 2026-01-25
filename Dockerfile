# Build stage
FROM golang:1.22-alpine AS builder

WORKDIR /app

# Install build dependencies
RUN apk add --no-cache git ca-certificates

# Copy go mod files
COPY go.mod go.sum ./
RUN go mod download

# Copy source code
COPY . .

# Build binaries
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /curator ./cmd/curator
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /curatord ./cmd/curatord

# CLI export stage - use with: docker build --target cli --output . .
FROM scratch AS cli
COPY --from=builder /curator /curator

# Runtime stage
FROM alpine:3.19

# Install runtime dependencies
RUN apk add --no-cache ca-certificates tzdata wget

# Create non-root user
RUN addgroup -g 1000 curator && \
    adduser -D -u 1000 -G curator curator

# Copy binaries from builder
COPY --from=builder /curator /usr/local/bin/curator
COPY --from=builder /curatord /usr/local/bin/curatord

# Create directories
RUN mkdir -p /etc/curator /data/library /data/priority && \
    chown -R curator:curator /data

# Switch to non-root user
USER curator

# Expose HTTP API port
EXPOSE 8080

# Health check
HEALTHCHECK --interval=30s --timeout=10s --start-period=5s --retries=3 \
    CMD wget -q --spider http://localhost:8080/health || exit 1

# Default command runs the daemon
ENTRYPOINT ["/usr/local/bin/curatord"]
CMD ["--config", "/etc/curator/curator.yaml", "--http", ":8080"]

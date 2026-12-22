# Stage 1: Build assets and pure Go binary (CGO=0)
FROM docker.io/library/golang:1.27-alpine AS builder

WORKDIR /app

# Install build tools, templ CLI, and standalone Tailwind CSS v4 CLI (Zero-Node.js)
RUN apk add --no-cache git curl ca-certificates && \
    go install github.com/a-h/templ/cmd/templ@v0.3.1100 && \
    curl -sSfL https://github.com/tailwindlabs/tailwindcss/releases/download/v4.3.5/tailwindcss-linux-x64 -o tailwindcss-linux-x64 && \
    chmod +x tailwindcss-linux-x64 && \
    mv tailwindcss-linux-x64 /usr/local/bin/tailwindcss

# Copy dependency manifests
COPY go.mod go.sum ./
RUN go mod download

# Copy application sources
COPY . .

# Generate Templ templates, compile Tailwind CSS, and build pure Go binary (CGO=0)
RUN templ generate && \
    tailwindcss -i ui/assets/input.css -o ui/assets/styles.css --minify && \
    tailwindcss -i ui/assets/admin_input.css -o ui/assets/admin.css --minify && \
    CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /app/bin/sitecraft main.go

# Stage 2: Minimal runtime image for Podman (Rootless OCI)
FROM docker.io/library/alpine:3.21

WORKDIR /app

# Install runtime certificates, timezone data, and optional cwebp encoder
RUN apk add --no-cache ca-certificates tzdata libwebp-tools

# Create dedicated unprivileged user and group for rootless Podman execution
RUN addgroup -S -g 10001 sitecraft && \
    adduser -S -u 10001 -G sitecraft -h /app sitecraft && \
    mkdir -p /data/uploads && \
    chown -R sitecraft:sitecraft /app /data

# Copy binary and presets from builder
COPY --from=builder --chown=sitecraft:sitecraft /app/bin/sitecraft /app/sitecraft
COPY --from=builder --chown=sitecraft:sitecraft /app/presets /app/presets

# Switch to unprivileged user
USER sitecraft:sitecraft

# Expose HTTP port
EXPOSE 8090

# Volume for persistent storage (SQLite WAL database & uploaded media)
VOLUME ["/data"]

ENV DATABASE_URL="file:/data/sitecraft.db?_pragma=busy_timeout(5000)" \
    UPLOADS_DIR="/data/uploads" \
    PORT=":8090"

HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
    CMD wget -qO- http://127.0.0.1:8090/health || exit 1

ENTRYPOINT ["/app/sitecraft"]
CMD ["serve", "--port=:8090"]

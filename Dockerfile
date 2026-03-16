# Stage 1: Build
FROM golang:1.25 AS builder
WORKDIR /app
# Copy module files first for layer caching — go mod download is a no-op with no deps
# but the layer structure is correct for when dependencies are added.
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o docbridge ./cmd/server

# Stage 2: Runtime
FROM debian:bookworm-slim

# Install LibreOffice (writer+calc covers docx<->pdf), curl for HEALTHCHECK.
# libreoffice-writer pulls libreoffice-common which handles PDF export.
RUN apt-get update && \
    apt-get install -y --no-install-recommends \
      libreoffice-writer \
      libreoffice-calc \
      curl && \
    rm -rf /var/lib/apt/lists/*

# Non-root user with a real home directory.
# LibreOffice needs a writable home to create its user profile (~/.config/libreoffice).
# Without a home dir, soffice fails silently on first run.
RUN useradd -r -u 1001 -g root -m -d /home/docbridge docbridge

WORKDIR /app
COPY --from=builder /app/docbridge .
RUN chown docbridge /app/docbridge

USER docbridge

EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=15s --retries=3 \
  CMD curl -f http://localhost:8080/health || exit 1

ENTRYPOINT ["./docbridge"]

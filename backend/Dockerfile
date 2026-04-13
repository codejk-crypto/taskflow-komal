# ─────────────────────────────────────────────
# Stage 1 – Build
# ─────────────────────────────────────────────
FROM golang:1.22-alpine AS builder

# Install build dependencies.
RUN apk add --no-cache git ca-certificates tzdata

WORKDIR /build

# Copy go.mod, download dependencies, then copy source.
COPY go.mod ./
RUN go mod download

# Copy source and generate go.sum + build in one step.
COPY . .
RUN go mod tidy && \
    CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -ldflags="-w -s" -o /build/taskflow ./cmd/server

# ─────────────────────────────────────────────
# Stage 2 – Runtime (minimal scratch image)
# ─────────────────────────────────────────────
FROM scratch

# Bring in TLS certificates and timezone data from the builder.
COPY --from=builder /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=builder /usr/share/zoneinfo /usr/share/zoneinfo

COPY --from=builder /build/taskflow /taskflow

EXPOSE 8080

ENTRYPOINT ["/taskflow"]

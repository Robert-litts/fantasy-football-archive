# Build stage
FROM golang:1.27.5-alpine AS builder
WORKDIR /app

# Install required tools for your Makefile
RUN apk add --no-cache make curl nodejs npm

# Install pinned templ and sqlc versions
RUN go install github.com/a-h/templ/cmd/templ@v0.3.1118
RUN go install github.com/sqlc-dev/sqlc/cmd/sqlc@v1.32.0

# Copy Go dependencies first
COPY go.mod go.sum ./
RUN go mod download

# Copy everything needed for the build
COPY . .

# Use your Makefile to build everything
RUN make assets/install
ARG VERSION=development
RUN test -s internal/static/js/app.js && test -s internal/static/js/htmx.min.js
RUN make build/api VERSION=${VERSION} && make build/sleeper-migrate

# Final stage
FROM scratch

# Copy SSL certificates for HTTPS support
COPY --from=builder /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/

# Copy the binaries from builder (with embedded static files and migrations)
COPY --from=builder /app/bin/api /api
COPY --from=builder /app/bin/sleeper-migrate /sleeper-migrate

# Command to run
ENTRYPOINT ["/api"]
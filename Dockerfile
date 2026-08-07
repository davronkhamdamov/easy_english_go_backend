FROM golang:1.22-alpine AS builder

WORKDIR /app

# Install git for fetching dependencies (no go.sum present)
RUN apk add --no-cache git

# Copy go.mod and download dependencies
COPY go.mod ./
RUN go mod download

# Copy source code
COPY . .

# Ensure all module dependencies are tidied
RUN go mod tidy

# Build static binary
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /api ./cmd/api

# --- Production stage ---
FROM alpine:3.20

RUN apk add --no-cache ca-certificates tzdata

WORKDIR /app

COPY --from=builder /api .

EXPOSE 8080

ENV ENV=production
ENV PORT=8080

CMD ["./api"]

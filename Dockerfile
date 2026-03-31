# Build stage
FROM golang:1.22-alpine AS builder

WORKDIR /build
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o once-mail ./cmd/server

# Runtime stage
FROM alpine:3.19

RUN apk --no-cache add ca-certificates
WORKDIR /app
COPY --from=builder /build/once-mail .
COPY public/ ./public/
COPY config.json .

EXPOSE 25
EXPOSE 3000
VOLUME ["/app/public"]
CMD ["./once-mail", "-config", "config.json"]

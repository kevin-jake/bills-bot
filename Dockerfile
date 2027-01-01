FROM golang:1.25-alpine AS builder

WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-w -s" -o bot ./cmd/bot

FROM alpine:3.20

RUN apk --no-cache add ca-certificates tzdata

WORKDIR /app

COPY --from=builder /app/bot .
COPY --from=builder /app/migrations ./migrations

ENV SQLITE_PATH=/data/bills.db

EXPOSE 8080

# Busybox's wget comes with Alpine. This expects LISTEN_ADDR to keep its default port.
HEALTHCHECK --start-period=30s CMD wget -q -O /dev/null http://127.0.0.1:8080/healthz || exit 1

ENTRYPOINT ["./bot"]

FROM golang:1.26.0-alpine3.22 AS builder

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY cmd ./cmd
COPY internal ./internal

RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/kubernetes-service ./cmd/server

FROM alpine:3.21.3

RUN apk add --no-cache ca-certificates \
    && addgroup -S -g 10001 kubepilot \
    && adduser -S -u 10001 -G kubepilot kubepilot

COPY --from=builder /out/kubernetes-service /usr/local/bin/kubernetes-service

USER 10001:10001

EXPOSE 8080

ENTRYPOINT ["/usr/local/bin/kubernetes-service"]

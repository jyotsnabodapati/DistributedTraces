FROM golang:1.23-alpine AS builder

WORKDIR /app

COPY go.mod ./
COPY pkg ./pkg
COPY services/notification-service ./services/notification-service

RUN go mod tidy
RUN CGO_ENABLED=0 GOOS=linux go build -o /notification-service ./services/notification-service

FROM alpine:3.20

RUN apk add --no-cache ca-certificates
COPY --from=builder /notification-service /notification-service

EXPOSE 8082

ENTRYPOINT ["/notification-service"]


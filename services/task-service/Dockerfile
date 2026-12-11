FROM golang:1.23-alpine AS builder

WORKDIR /app

COPY go.mod ./
COPY pkg ./pkg
COPY services/task-service ./services/task-service

RUN go mod tidy
RUN CGO_ENABLED=0 GOOS=linux go build -o /task-service ./services/task-service

FROM alpine:3.20

RUN apk add --no-cache ca-certificates
COPY --from=builder /task-service /task-service

EXPOSE 8081

ENTRYPOINT ["/task-service"]


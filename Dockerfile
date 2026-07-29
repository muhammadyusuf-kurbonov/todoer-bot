FROM golang:1.26-alpine AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /todoer-bot .

FROM alpine:3.19
RUN apk add --no-cache ca-certificates tzdata
COPY --from=builder /todoer-bot /usr/local/bin/todoer-bot
COPY migrations/ /migrations/
VOLUME /data
ENV TODOER_DB_PATH=/data/tasks.db
ENV TODOER_MIGRATIONS_DIR=/migrations
CMD ["todoer-bot"]

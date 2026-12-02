# Compiled Binary không rác bộ nhớ — build tĩnh, ~25MB, RAM idle ~30-80MB (mục 2 Kiến trúc).
FROM golang:1.24-alpine AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /out/dev1002-api-core ./cmd/server
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /out/seedimport ./cmd/seedimport

FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata
WORKDIR /app
COPY --from=builder /out/dev1002-api-core ./dev1002-api-core
COPY --from=builder /out/seedimport ./seedimport
COPY migrations ./migrations
EXPOSE 8080
ENTRYPOINT ["./dev1002-api-core"]

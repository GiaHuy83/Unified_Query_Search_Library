# Stage 1: Build Go binary
FROM golang:1.22-alpine AS builder
WORKDIR /src

COPY go.mod ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/unified-query ./cmd/server

# Stage 2: Minimal runtime image
FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata
WORKDIR /app

COPY --from=builder /out/unified-query /app/unified-query

ENV PORT=8086
EXPOSE 8086

ENTRYPOINT ["/app/unified-query"]

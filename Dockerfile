# Stage 1: Build the Go binary
FROM golang:1.22-alpine AS builder
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o reginvolver main.go

# Stage 2: Run the Go binary
FROM alpine:3.18
WORKDIR /app
COPY --from=builder /app/reginvolver /app/reginvolver
EXPOSE 8080
ENTRYPOINT ["/app/reginvolver"]

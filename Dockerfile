# syntax=docker/dockerfile:1

FROM golang:1.26.1-alpine AS builder

WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -ldflags="-s -w" -o /bin/ib-server ./cmd/server && \
    CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -ldflags="-s -w" -o /bin/ib ./cmd/ib

FROM gcr.io/distroless/static:nonroot

COPY --from=builder /bin/ib-server /ib-server
COPY --from=builder /bin/ib /ib

USER nonroot:nonroot

EXPOSE 8080

ENTRYPOINT ["/ib-server"]

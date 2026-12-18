FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /out/server ./cmd/server

FROM alpine:3.20
RUN apk add --no-cache git ca-certificates
COPY --from=build /out/server /usr/local/bin/server
ENV SLIPWAY_LISTEN_ADDR=:8080 \
    SLIPWAY_DB_PATH=/data/slipway.db
EXPOSE 8080
ENTRYPOINT ["server"]

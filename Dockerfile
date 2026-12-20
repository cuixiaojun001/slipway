# Build stages run on the build machine and cross-compile, so multi-arch images stay fast.
FROM --platform=$BUILDPLATFORM node:22-alpine AS web
WORKDIR /web
COPY web/package.json web/package-lock.json* ./
RUN npm install --no-audit --no-fund
COPY web ./
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS build
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /web/dist /src/web/dist
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -o /out/server ./cmd/server

FROM alpine:3.20
RUN apk add --no-cache git ca-certificates
COPY --from=build /out/server /usr/local/bin/server
ENV SLIPWAY_LISTEN_ADDR=:8080 \
    SLIPWAY_DB_PATH=/data/slipway.db
EXPOSE 8080
ENTRYPOINT ["server"]

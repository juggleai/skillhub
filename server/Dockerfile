FROM golang:1.25-alpine AS build

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/skillhub ./cmd/server

FROM alpine:3.22

RUN apk add --no-cache ca-certificates tzdata \
    && addgroup -S -g 10001 skillhub \
    && adduser -S -D -H -u 10001 -G skillhub skillhub \
    && mkdir -p /data/objects \
    && chown -R skillhub:skillhub /data
COPY --from=build /out/skillhub /usr/local/bin/skillhub

USER skillhub
EXPOSE 8080
VOLUME ["/data/objects"]
HEALTHCHECK --interval=10s --timeout=3s --start-period=10s \
  CMD wget -qO- http://127.0.0.1:8080/ready || exit 1
ENTRYPOINT ["/usr/local/bin/skillhub"]

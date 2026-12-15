# syntax=docker/dockerfile:1

FROM golang:1.27.4-alpine AS build

WORKDIR /src

# Dependencies first, so this layer is cached until go.mod/go.sum change.
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/app ./main.go

FROM alpine:3.22

RUN apk add --no-cache ca-certificates tzdata curl \
    && adduser -D -H -u 10001 app \
    && mkdir -p /app/logs \
    && chown app:app /app/logs

WORKDIR /app

COPY --from=build /out/app ./app
# config.yaml holds non-secret defaults. Secrets come from the environment at
# runtime (docker compose env_file, Kubernetes secrets, ...), never from the image.
COPY config.yaml ./config.yaml

USER app

EXPOSE 8888
ENTRYPOINT ["./app"]
CMD ["service"]

FROM node:22-alpine AS frontend-build
WORKDIR /src

COPY package.json package-lock.json ./
RUN npm ci

COPY assets ./assets
COPY cmd/server/templates ./cmd/server/templates
COPY cmd/server/static ./cmd/server/static
COPY tailwind.config.js ./tailwind.config.js
RUN npm run build


FROM golang:1.25-bookworm AS build
WORKDIR /src

ARG TARGETOS=linux
ARG TARGETARCH=amd64

COPY go.mod go.sum ./
RUN go mod download

COPY . .
COPY --from=frontend-build /src/cmd/server/static/app.css ./cmd/server/static/app.css
COPY --from=frontend-build /src/cmd/server/static/app.js ./cmd/server/static/app.js

RUN CGO_ENABLED=1 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/server


FROM debian:bookworm-slim AS production
WORKDIR /app

RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates tzdata \
    && rm -rf /var/lib/apt/lists/* \
    && groupadd --system app \
    && useradd --system --gid app --create-home --home-dir /app app \
    && mkdir -p /app/data \
    && chown -R app:app /app

COPY --from=build /out/server /app/server

USER app

ENV HTTP_ADDR=:8080
ENV SQLITE_PATH=data/app.sqlite3
ENV COOKIE_SECURE=false
ENV SITE_NAME="Eigen Spiez"

VOLUME ["/app/data"]
EXPOSE 8080

ENTRYPOINT ["/app/server"]

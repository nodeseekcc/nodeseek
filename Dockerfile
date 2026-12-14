# syntax=docker/dockerfile:1
FROM node:24-alpine AS frontend
WORKDIR /src/web/frontend
COPY web/frontend/package.json web/frontend/package-lock.json ./
RUN npm ci
COPY web/frontend ./
RUN npm run build

FROM golang:1.25-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN sh scripts/extract-markdown.sh
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/nodeseek ./cmd/server && \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/import-discourse ./cmd/import-discourse

FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata && adduser -D -H app
WORKDIR /app
COPY --from=build /out/nodeseek /out/import-discourse /app/
COPY web/public /app/web/public
COPY --from=frontend /src/web/public/static/next /app/web/public/static/next
ENV LISTEN=:8080 PUBLIC_DIR=/app/web/public
USER app
EXPOSE 8080
ENTRYPOINT ["/app/nodeseek"]

# Stage 1: Build Svelte 5 frontend (~70 KB gzipped)
FROM node:22-alpine AS web-build
WORKDIR /app/web
COPY web/package*.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

# Stage 2: Build static Go backend binary (~11 MB)
FROM golang:1.27-alpine AS server-build
WORKDIR /app/server
COPY server/go.mod server/go.sum ./
RUN go mod download
COPY server/ ./
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o syncorx-server .

# Stage 3: Tiny runtime image
FROM alpine:3.21
RUN apk add --no-cache ca-certificates
WORKDIR /app
COPY --from=server-build /app/server/syncorx-server /app/syncorx-server
COPY --from=web-build /app/web/dist /app/web/dist

ENV SYNCORX_ADDR=:8080
ENV SYNCORX_STATIC=/app/web/dist
EXPOSE 8080

CMD ["/app/syncorx-server"]

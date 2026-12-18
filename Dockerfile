# Stage 1: Build React frontend
FROM node:22-alpine AS web-builder
WORKDIR /app/web
RUN npm install -g pnpm@12
COPY web/package.json web/pnpm-lock.yaml web/pnpm-workspace.yaml* ./
RUN pnpm install --frozen-lockfile
COPY web/ ./
RUN pnpm run build

# Stage 2: Build static Go binary
FROM golang:1.24-alpine AS go-builder
WORKDIR /app
COPY go.mod go.sum* ./
RUN go mod download
COPY . ./
COPY --from=web-builder /app/web/dist ./web/dist
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/lazyoption ./cmd/lazyoption

# Stage 3: Minimal runtime image
FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata
WORKDIR /app
COPY --from=go-builder /out/lazyoption /app/lazyoption
VOLUME ["/app/data"]
EXPOSE 8080
ENTRYPOINT ["/app/lazyoption"]
CMD ["--host", "0.0.0.0", "--port", "8080", "--data", "/app/data"]

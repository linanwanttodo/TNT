# --- build webapp ---
FROM node:24-alpine AS web
WORKDIR /src/webapp
COPY webapp/package*.json ./
RUN npm ci --no-audit --no-fund
COPY webapp/ ./
RUN npm run build

# --- build Go server ---
FROM golang:1.26-alpine AS gobuild
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . ./
RUN CGO_ENABLED=0 go build -o /out/tnt-server ./cmd/tnt-server

# --- runtime ---
FROM alpine:3.20
RUN adduser -D -u 10001 app
WORKDIR /app
COPY --from=gobuild /out/tnt-server /app/tnt-server
COPY --from=web /src/webapp/dist /app/webapp/dist
ENV PORT=8787
USER app
EXPOSE 8787
ENTRYPOINT ["/app/tnt-server", "-addr", "0.0.0.0:8787"]

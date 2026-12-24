FROM docker.io/library/node:22-bookworm-slim AS web-build
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

FROM docker.io/library/golang:1.26-alpine AS api-build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY server/ ./server/
RUN CGO_ENABLED=0 go build -trimpath -o /reve ./server

FROM docker.io/library/debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends poppler-utils tesseract-ocr tesseract-ocr-spa && rm -rf /var/lib/apt/lists/*
WORKDIR /app
COPY --from=api-build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=api-build /reve /app/reve
COPY --from=web-build /src/web/dist /app/web/dist
USER 65532:65532
ENV REVE_ADDR=:8080
EXPOSE 8080
ENTRYPOINT ["/app/reve"]
CMD ["serve"]

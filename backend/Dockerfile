# Acompanha o `go` do `go.mod` (hoje 1.26.0). Imagem mais velha que o módulo
# ainda **compila** — o Go baixa a toolchain que falta —, mas passa a baixar
# ~100 MB a cada build, e o deploy é o único lugar onde isso apareceria.
FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -ldflags="-s -w -X main.version=${VERSION}" -o /bin/server ./cmd/server

FROM alpine:3.22
RUN apk add --no-cache ca-certificates tzdata && adduser -D -u 10001 app
USER app
COPY --from=build /bin/server /app/server
EXPOSE 8080
ENTRYPOINT ["/app/server"]

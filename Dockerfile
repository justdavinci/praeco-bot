FROM golang:1.26-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=1 go build -buildvcs=false -trimpath -ldflags="-s -w" -o /out/praeco ./cmd/praeco

FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates tzdata fonts-dejavu-core \
    && rm -rf /var/lib/apt/lists/* \
    && groupadd --gid 10001 praeco \
    && useradd --uid 10001 --gid 10001 --home-dir /app --no-create-home praeco \
    && mkdir -p /app/data && chown 10001:10001 /app/data
COPY --from=build /out/praeco /usr/local/bin/praeco
WORKDIR /app
USER 10001:10001
ENV PRAECO_DATA_DIR=/app/data
ENTRYPOINT ["/usr/local/bin/praeco"]
CMD ["run"]

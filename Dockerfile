FROM rust:1-bookworm AS rust-builder
WORKDIR /src
COPY crates/builder ./crates/builder
RUN cargo build --release --manifest-path crates/builder/Cargo.toml

# Stage 1: Build the UI from the pulsar-hub repository (products/docyard), passed as the
# "hub" build context:  docker build --build-context hub=../pulsar-hub .
FROM node:22-alpine AS web-builder
ENV COREPACK_ENABLE_DOWNLOAD_PROMPT=0
RUN corepack enable
WORKDIR /hub
COPY --from=hub . .
RUN pnpm install --frozen-lockfile --filter "@pulsar/docyard..."
RUN pnpm --filter @pulsar/docyard typecheck && pnpm --filter @pulsar/docyard build

FROM golang:1.27-bookworm AS go-builder
WORKDIR /src
COPY go.mod go.sum* ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY --from=web-builder /hub/products/docyard/dist/ ./internal/webembed/dist
RUN CGO_ENABLED=0 go build -o /out/docyard ./cmd/docyard

FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates git && rm -rf /var/lib/apt/lists/*
RUN useradd -m -u 10001 docyard
WORKDIR /app
COPY --from=go-builder /out/docyard /usr/local/bin/docyard
COPY --from=rust-builder /src/crates/builder/target/release/docyard-builder /usr/local/bin/docyard-builder
RUN mkdir -p /app/data && chown -R docyard:docyard /app
USER docyard
ENV DOCYARD_PORT=8090
ENV DOCYARD_DATA_DIR=/app/data
ENV DOCYARD_BUILDER_BIN=/usr/local/bin/docyard-builder
EXPOSE 8090
CMD ["docyard", "serve"]

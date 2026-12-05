.PHONY: build build-rust build-web build-web-hub build-go migrate seed test test-rust test-go dev clean

export COREPACK_ENABLE_DOWNLOAD_PROMPT=0

build-rust:
	cargo build --release --manifest-path crates/builder/Cargo.toml
	mkdir -p bin
	cp crates/builder/target/release/docyard-builder bin/docyard-builder

build-web:
	pnpm --dir web install --frozen-lockfile || pnpm --dir web install
	pnpm --dir web typecheck
	pnpm --dir web build
	rm -rf internal/webembed/dist/*
	cp -R web/apps/studio/dist/* internal/webembed/dist/

# The Studio UI now lives in the pulsar-hub repository (products/docyard); web/ is the old copy.
HUB_REPO ?= ../pulsar-hub

build-web-hub:
	cd $(HUB_REPO) && pnpm install --frozen-lockfile
	cd $(HUB_REPO) && pnpm --filter @pulsar/docyard typecheck
	cd $(HUB_REPO) && pnpm --filter @pulsar/docyard build
	rm -rf internal/webembed/dist/*
	cp -R $(HUB_REPO)/products/docyard/dist/* internal/webembed/dist/

build-go:
	go build -o bin/docyard ./cmd/docyard

build: build-rust build-web build-go

migrate:
	go run ./cmd/docyard migrate

seed:
	go run ./cmd/docyard seed

test-rust:
	cargo test --manifest-path crates/builder/Cargo.toml

test-go:
	go test -race -v ./...

test: test-rust test-go
	pnpm --dir web typecheck
	pnpm --dir web build

dev:
	go run ./cmd/docyard serve

clean:
	rm -rf bin/ crates/builder/target/ internal/webembed/dist/*
	touch internal/webembed/dist/.gitkeep

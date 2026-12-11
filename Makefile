SHELL := /bin/bash
GO_DIR := implementations/go
GO_MIGRATIONS := $(GO_DIR)/internal/database/migrations
SQLC := github.com/sqlc-dev/sqlc/cmd/sqlc@v1.31.1

.PHONY: setup dev dev-backend dev-frontend setup-token build build-rust test lint check race benchmark release generate migrations test-e2e test-compatibility test-rust-compatibility

setup:
	npm --prefix frontend ci
	cd $(GO_DIR) && go mod download

migrations:
	@mkdir -p $(GO_MIGRATIONS)
	@for migration in database/migrations/*.sql; do \
	  staged=$$(mktemp "$(GO_MIGRATIONS)/.stage.XXXXXX") && \
	  cp "$$migration" "$$staged" && mv "$$staged" "$(GO_MIGRATIONS)/$$(basename "$$migration")" || exit; \
	done

dev: migrations
	./scripts/dev.sh

dev-backend: migrations
	OPPS_VITE_PROXY=1 ./scripts/dev.sh backend

dev-frontend:
	npm --prefix frontend run dev

setup-token: migrations
	@./scripts/dev.sh setup

build: migrations
	./scripts/build.sh

build-rust:
	npm --prefix frontend run build
	cargo build --locked --release --manifest-path implementations/rust/Cargo.toml

test: migrations
	./scripts/test.sh

lint: migrations
	cd $(GO_DIR) && go vet ./...
	test -z "$$(gofmt -l $(GO_DIR)/cmd $(GO_DIR)/internal)"
	npm --prefix frontend run check

check: lint test
	python3 scripts/check-contracts.py

race: migrations
	cd $(GO_DIR) && go test -race ./...

test-e2e: build
	npm --prefix frontend run test:e2e

test-compatibility: build
	python3 scripts/check-runtime-compatibility.py dist/opps

test-rust-compatibility: build-rust
	python3 scripts/check-runtime-compatibility.py implementations/rust/target/release/opps

benchmark: migrations
	./scripts/benchmark.sh

release: migrations
	./scripts/release.sh

generate:
	go run $(SQLC) generate

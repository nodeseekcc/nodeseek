GO ?= go
BIN := bin/nodeseek

.PHONY: build run test vet up down docker seed seed-clean frontend frontend-next check-assets

# The frontend assets of the original site must be in web/public (see README).
check-assets:
	sha256sum -c --quiet web/frontend-assets.sha256

# Generates internal/markdown/js/nsk_markdown.js from the frontend assets.
frontend:
	sh scripts/extract-markdown.sh

# Builds the rewritten UI (web/frontend) into web/public/static/next.
frontend-next:
	cd web/frontend && npm ci && npm run build

build: frontend
	$(GO) build -o $(BIN) ./cmd/server

run: build
	TEMPLATE_DIR=web/templates ./$(BIN)

test:
	$(GO) test ./...

vet:
	$(GO) vet ./...

# start postgres + redis only (for `make run`)
up:
	docker compose up -d postgres redis

# full stack in containers
docker:
	docker compose --profile app up -d --build

down:
	docker compose --profile app down

# mock members/posts/replies for local development (needs DATABASE_URL / REDIS_ADDR, see README)
seed:
	$(GO) run ./cmd/seed

seed-clean:
	$(GO) run ./cmd/seed -clean

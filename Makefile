.PHONY: dev-api dev-web web-install build-web build-api build test fmt

WEB_DIR := apps/web
DIST_DIR := apps/api/internal/web/dist

# Chạy backend Go ở cổng 8080, cho phép Next dev (cổng 3000) gọi sang.
dev-api:
	go run ./apps/api/cmd/server -addr :8080 -dir ./music -cors http://localhost:3000

web-install:
	cd $(WEB_DIR) && npm ci

# Chạy Next dev ở cổng 3000 (dùng NEXT_PUBLIC_API_BASE trong apps/web/.env.development).
dev-web:
	cd $(WEB_DIR) && npm run dev -- -p 3000

# Build static frontend và copy vào chỗ Go nhúng (go:embed).
build-web:
	cd $(WEB_DIR) && npm ci
	cd $(WEB_DIR) && npm run build
	rm -rf $(DIST_DIR)
	mkdir -p $(DIST_DIR)
	cp -R $(WEB_DIR)/out/. $(DIST_DIR)/
	touch $(DIST_DIR)/.gitkeep

build-api:
	mkdir -p bin
	go build -trimpath -o bin/mp3radio ./apps/api/cmd/server

build: build-web build-api

test:
	go test ./...
	cd $(WEB_DIR) && npm test

fmt:
	gofmt -w apps

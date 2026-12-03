.PHONY: dev run test build docker hash notion-setup

# Run locally without Notion (leads in memory). Uses your .env for the login.
dev:
	set -a; [ -f .env ] && . ./.env; set +a; DEV_MEMORY_STORE=true SECURE_COOKIES=false go run ./cmd/server

# Run locally against your real Notion databases.
run:
	set -a; . ./.env; set +a; SECURE_COOKIES=false go run ./cmd/server

test:
	gofmt -l . && go vet ./... && go test -race ./...

build:
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o server ./cmd/server

docker:
	docker build -t aftermorphe-studio .

hash:
	go run ./cmd/hashpw

# Usage: make notion-setup PARENT=<Notion page URL>
notion-setup:
	set -a; . ./.env; set +a; go run ./cmd/notion-setup -parent "$(PARENT)"

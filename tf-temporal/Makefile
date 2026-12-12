.PHONY: deps test test-api test-worker vet temporal api worker

deps:
	cd api && go mod tidy
	cd worker && go mod tidy

test: test-api test-worker

test-api:
	cd api && go test -race -cover ./...

test-worker:
	cd worker && go test -race -cover ./...

vet:
	cd api && go vet ./...
	cd worker && go vet ./...

# Serveur Temporal de dev (UI sur http://localhost:8233)
temporal:
	temporal server start-dev

worker:
	cd worker && TF_TEMPLATE_DIR=./terraform go run ./cmd/worker

api:
	cd api && go run ./cmd/api

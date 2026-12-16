.PHONY: up seed migrate run test
export VAULT_TOKEN ?= dev-root

VAULT = docker compose exec -e VAULT_ADDR=http://127.0.0.1:8200 -e VAULT_TOKEN=$(VAULT_TOKEN) vault vault

up: ## PostgreSQL et Vault
	docker compose up -d

seed: ## secrets de développement
	$(VAULT) kv put secret/workflow-api/database password=dev-password
	$(VAULT) kv put secret/workflow-api/tokens admin=admin-token-0123456789 team-a=team-a-token-0123456789

migrate:
	go run ./cmd/api migrate

run:
	go run ./cmd/api

test: ## avec PostgreSQL si TEST_DATABASE_DSN est défini
	go test -race ./...

.PHONY: deps temporal worker worker-heavy api demo

deps:
	go mod tidy

# Serveur Temporal local : namespace unique + search attribute Team
temporal:
	temporal server start-dev \
		--namespace workflows \
		--search-attribute Team=Keyword \
		--db-filename temporal-dev.db

worker:
	TASK_QUEUE=default go run ./cmd/worker

worker-heavy:
	TASK_QUEUE=heavy go run ./cmd/worker

api:
	go run ./cmd/api

demo:
	./demo.sh

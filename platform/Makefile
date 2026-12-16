MODULES := shared api worker

.PHONY: tidy test vet run-api run-worker

tidy:
	@for m in $(MODULES); do echo "==> $$m"; (cd $$m && go mod tidy) || exit 1; done

test:
	@for m in $(MODULES); do echo "==> $$m"; (cd $$m && go test ./...) || exit 1; done

vet:
	@for m in $(MODULES); do echo "==> $$m"; (cd $$m && go vet ./...) || exit 1; done

run-api:
	cd api && go run ./cmd/api

run-worker:
	cd worker && go run ./cmd/worker

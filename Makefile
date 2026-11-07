.PHONY: run test lint

run:
	cd apps/server && go run ./cmd/server

test:
	# -p 1: DB-backed packages share one test database and truncate it.
	cd apps/server && go test -p 1 ./...
	python3 scripts/test_architecture_check.py

lint:
	cd apps/server && go vet ./...
	python3 scripts/architecture_check.py

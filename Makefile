.PHONY: run test lint

run:
	cd apps/server && go run ./cmd/server

test:
	cd apps/server && go test ./...

lint:
	cd apps/server && go vet ./...

.PHONY: test vet fmt check run build migrate docker db-test store-test

test:     ## unit tests (store tests skip themselves without TEST_DATABASE_URL)
	go test -race -count=1 ./...

vet:
	go vet ./...

fmt:      ## fails if any file is not gofmt'ed
	@test -z "$$(gofmt -l .)" || (gofmt -l . && echo "run: gofmt -w ." && exit 1)

check: fmt vet test

run:      ## needs DATABASE_URL
	go run ./cmd/api

build:
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/api ./cmd/api
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/migrate ./cmd/migrate

migrate:  ## needs DATABASE_URL
	go run ./cmd/migrate up

docker:   ## image with /api, /migrate, /adminctl
	docker build -t carbooking-api .

db-test:  ## schema tests against a throwaway Postgres in Docker
	./db/tests/run.sh

store-test: ## store tests against a throwaway Postgres in Docker
	./db/tests/store.sh

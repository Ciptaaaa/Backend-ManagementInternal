MIGRATE=migrate
DB_URL=postgres://$(DB_USER):$(DB_PASSWORD)@$(DB_HOST):$(DB_PORT)/$(DB_NAME)?sslmode=$(DB_SSLMODE)

.PHONY: run build test vet lint migrate-up migrate-down migrate-status seed

run:
	go run ./cmd/server

build:
	go build -o bin/server ./cmd/server

test:
	go test ./...

vet:
	go vet ./...

lint:
	golangci-lint run

migrate-up:
	$(MIGRATE) -path database/migrations -database "$(DB_URL)" up

migrate-down:
	$(MIGRATE) -path database/migrations -database "$(DB_URL)" down 1

migrate-status:
	$(MIGRATE) -path database/migrations -database "$(DB_URL)" version

seed:
	RUN_SEED=true go run ./cmd/server

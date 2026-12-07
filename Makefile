SHELL := /bin/bash

.PHONY: generate migrate migrate-down migrate-status run build test test-integration lint

COVERAGE_FILE ?= /tmp/trip-service-coverage.out

define load_env
set -a; source .env.example || exit 1; source .env || exit 1; set +a;
endef

generate:
	go tool oapi-codegen \
		-generate types,chi-server \
		-package api \
		-include-operation-ids createTrip,getTrip,finishTrip,createTripPosition,listTripPositions,health,ready \
		-o internal/generated/api.gen.go \
		contracts/openapi/trip-service.openapi.yaml
	protoc \
		--plugin=protoc-gen-go="$$(go tool -n protoc-gen-go)" \
		--plugin=protoc-gen-go-grpc="$$(go tool -n protoc-gen-go-grpc)" \
		--go_out=internal/generated --go_opt=paths=source_relative \
		--go-grpc_out=internal/generated --go-grpc_opt=paths=source_relative \
		-I contracts/proto \
		contracts/proto/trip/v1/trip_service.proto \
		contracts/proto/push/v1/push.proto
	go generate ./...

migrate:
	@$(load_env) go tool goose -dir migrations postgres "$$DATABASE_URL" up

migrate-down:
	@$(load_env) go tool goose -dir migrations postgres "$$DATABASE_URL" down

migrate-status:
	@$(load_env) go tool goose -dir migrations postgres "$$DATABASE_URL" status

run:
	@$(load_env) go run ./cmd/trip-service

build:
	go build ./...

test:
	go test -race -count=2 ./...
	go test -coverprofile=$(COVERAGE_FILE) ./internal/domain/... ./internal/usecase/...
	go tool cover -func=$(COVERAGE_FILE)

test-integration:
	@$(load_env) go test -race -count=2 -tags=integration ./internal/repository/... ./internal/consumer/...

lint:
	golangci-lint run

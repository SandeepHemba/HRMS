SERVICES := hrms-identity hrms-workforce hrms-time hrms-payroll hrms-operations hrms-platform hrms-gateway
COMPOSE  := docker compose -f deploy/docker-compose.yml --env-file deploy/.env --profile dev

.PHONY: sqlc build vet test test-all tidy up down logs
sqlc:
	cd shared && sqlc generate
build:
	cd shared && go build ./...
	@for s in $(SERVICES); do (cd services/$$s && go build ./...) || exit 1; done
vet:
	cd shared && go vet -tags integration ./...
	@for s in $(SERVICES); do (cd services/$$s && go vet -tags integration ./...) || exit 1; done
	cd tests && go vet -tags integration ./...
# unit tests only (fast)
test:
	cd shared && go test ./... -count=1
	@for s in $(SERVICES); do (cd services/$$s && go test ./... -count=1) || exit 1; done
# everything, including integration tests on an embedded Postgres (several minutes)
test-all:
	cd shared && go test -tags integration ./... -count=1
	@for s in $(SERVICES); do (cd services/$$s && go test -tags integration ./... -count=1) || exit 1; done
	cd tests && go test -tags integration ./... -count=1
tidy:
	cd shared && go mod tidy
	@for s in $(SERVICES); do (cd services/$$s && go mod tidy) || exit 1; done
	cd tests && go mod tidy
up:
	$(COMPOSE) up -d --build
down:
	$(COMPOSE) down
logs:
	$(COMPOSE) logs -f $(SERVICES)

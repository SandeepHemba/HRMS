.PHONY: sqlc build vet test tidy up down logs migrate-new
sqlc:
	sqlc generate
build:
	go build ./...
vet:
	go vet ./...
test:
	go test ./... -count=1
tidy:
	go mod tidy
up:
	docker compose -f ../deploy/docker-compose.yml --env-file ../deploy/.env --profile dev up -d --build
down:
	docker compose -f ../deploy/docker-compose.yml --env-file ../deploy/.env --profile dev down
logs:
	docker compose -f ../deploy/docker-compose.yml --env-file ../deploy/.env logs -f api worker
# make migrate-new name=add_employees  -> timestamped up/down pair
migrate-new:
	@ts=$$(date -u +%Y%m%d%H%M%S); touch db/migrations/$${ts}_$(name).up.sql db/migrations/$${ts}_$(name).down.sql; echo db/migrations/$${ts}_$(name).*

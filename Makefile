# sqlark — tareas de desarrollo. `make help` lista los objetivos.

BINARY   := sqlark
PKG      := github.com/Abdiel130/sqlark
# Versión general: primera línea de CHANGELOG.md (# version=x.y.z). Si el código no es
# exactamente el tag vX.Y.Z se agrega +g<commit>[.dirty] (ver scripts/version.sh).
VERSION  ?= $(shell ./scripts/version.sh)
COMMIT   ?= $(shell git rev-parse --short HEAD 2>/dev/null)
DATE     ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS  := -s -w \
	-X $(PKG)/internal/buildinfo.Version=$(VERSION) \
	-X $(PKG)/internal/buildinfo.Commit=$(COMMIT) \
	-X $(PKG)/internal/buildinfo.Date=$(DATE)

COMPOSE  := docker compose -f deploy/compose.test.yml
export SQLARK_TEST_MYSQL_DSN   ?= mysql://root:sqlark@127.0.0.1:13306/sqlark
export SQLARK_TEST_MARIADB_DSN ?= mariadb://root:sqlark@127.0.0.1:13307/sqlark

.DEFAULT_GOAL := help
.PHONY: help build run check test test-integration cover bench lint fmt vet tidy install uninstall snapshot db-up db-down clean

help: ## Muestra esta ayuda
	@grep -hE '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN{FS=":.*?## "}{printf "  \033[36m%-18s\033[0m %s\n",$$1,$$2}'

build: ## Compila bin/sqlark (estático, sin CGO)
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o bin/$(BINARY) ./cmd/sqlark

run: build ## Compila y ejecuta (ARGS="ping archivo.db")
	./bin/$(BINARY) $(ARGS)

test: ## Pruebas unitarias (SQLite en memoria/archivo temporal)
	go test -race ./...

test-integration: ## Pruebas contra MySQL y MariaDB reales (requiere `make db-up`)
	go test -race -tags integration -count=1 ./...

cover: ## Cobertura de pruebas
	go test -coverprofile=coverage.out ./... && go tool cover -func=coverage.out | tail -1

bench: ## Metas de rendimiento (arranque y tabla de 1M filas, en SQLite temporal)
	go test -run '^$$' -bench . -benchmem ./internal/tui/ ./internal/data/

check: ## Mismas validaciones que el CI del PR (scripts/check.sh)
	./scripts/check.sh

lint: ## golangci-lint con la versión fijada en scripts/check.sh
	./scripts/check.sh --lint-only

fmt: ## Formatea el código
	gofmt -w .

vet: ## go vet
	go vet ./...

tidy: ## Ordena go.mod/go.sum
	go mod tidy

install: ## Compila desde el código e instala en ~/.local/bin
	./install.sh --from-source

uninstall: ## Quita el binario instalado
	./install.sh --uninstall

snapshot: ## Release local de prueba con goreleaser (dist/)
	goreleaser release --snapshot --clean

db-up: ## Levanta MySQL 8.4 (13306) y MariaDB 11.4 (13307) para pruebas
	$(COMPOSE) up -d --wait

db-down: ## Apaga y borra los contenedores de prueba
	$(COMPOSE) down -v

clean: ## Borra artefactos de compilación
	rm -rf bin dist coverage.out

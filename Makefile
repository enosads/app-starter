GO     ?= go
GOBIN  ?= $(shell $(GO) env GOPATH)/bin

# Porta 5433 para não conflitar com um Postgres local na 5432. Com dois projetos na
# mesma máquina: `POSTGRES_PORT=5544 make compose-up be-run`.
export POSTGRES_PORT ?= 5433
DATABASE_URL ?= postgres://starter:starter@localhost:$(POSTGRES_PORT)/starter?sslmode=disable

# O `be-run` migra sozinho no boot, como o Fly, o homolog e o CI. Para desligar,
# útil quando outra worktree divide o mesmo banco: `MIGRATE_ON_START=0 make be-run`.
MIGRATE_ON_START ?= 1

.PHONY: help compose-up compose-down migrate-up migrate-down migrate-create sqlc-gen sqlc-prepare \
        be-build be-test be-run be-lint be-fmt be-tidy smoke deploy-gate-test next-version-test \
        api-docs api-spec docs-check lang-check lang-check-shrink test-impact \
        ios-gen ios-build ios-test android-build android-test

help:
	@echo "Backend:"
	@echo "  make compose-up       - sobe o Postgres 18 (porta 5433) via docker compose"
	@echo "  make compose-down     - para o Postgres (mantém o volume)"
	@echo "  make be-run           - roda o servidor local (porta 8080), migrando no boot"
	@echo "  make be-test          - testes com race detector, contra o Postgres local"
	@echo "  make be-lint          - golangci-lint"
	@echo "  make be-build, be-fmt, be-tidy"
	@echo "  make migrate-up       - aplica migrations pendentes"
	@echo "  make migrate-down     - reverte a última migration"
	@echo "  make migrate-create name=<nome> - cria o par .up/.down.sql"
	@echo "  make sqlc-gen         - regenera o código do sqlc"
	@echo "  make sqlc-prepare     - prepara toda consulta gerada no banco (acha erro de tipo)"
	@echo "  make smoke            - a API de ponta a ponta via curl (servidor no ar)"
	@echo "  make api-docs         - abre a documentação da API (servidor no ar)"
	@echo "  make api-spec         - salva o OpenAPI em backend/openapi.json"
	@echo "iOS:"
	@echo "  make ios-gen, ios-build, ios-test"
	@echo "Android:"
	@echo "  make android-build, android-test"
	@echo "Regras e entrega:"
	@echo "  make docs-check       - links, âncoras e tetos da documentação"
	@echo "  make lang-check       - identificadores e nomes de arquivo em inglês"
	@echo "  make lang-check-shrink - tira da baseline os nomes já renomeados"
	@echo "  make test-impact      - casos do caderno que esta branch pede para retestar"
	@echo "  make deploy-gate-test - o gate do deploy, com flyctl e curl falsos"
	@echo "  make next-version-test - a numeração das versões do app"

compose-up:
	cd backend && docker compose up -d --wait

compose-down:
	cd backend && docker compose down

migrate-up:
	$(GOBIN)/migrate -path backend/migrations -database "$(DATABASE_URL)" up

migrate-down:
	$(GOBIN)/migrate -path backend/migrations -database "$(DATABASE_URL)" down 1

migrate-create:
	@test -n "$(name)" || (echo "uso: make migrate-create name=<nome_descritivo>" && exit 1)
	$(GOBIN)/migrate create -ext sql -dir backend/migrations -seq -digits 4 $(name)

sqlc-gen:
	cd backend && sqlc generate

# Manda o Postgres **preparar** toda consulta gerada. O sqlc valida sintaxe e
# nomes de coluna; a dedução de tipo dos parâmetros só o banco faz: um `$1` lido
# como enum num lugar e como `text` noutro passa no sqlc e quebra em produção.
# Precisa do schema no banco, não de credencial nem de servidor no ar, e por isso
# alcança também as consultas que nenhum teste executa.
sqlc-prepare:
	cd backend && DATABASE_URL="$(DATABASE_URL)" $(GO) run ./cmd/sqlcprepare -migrate

be-build:
	cd backend && $(GO) build ./...

be-test:
	cd backend && DATABASE_URL="$(DATABASE_URL)" $(GO) test ./... -race

be-run:
	cd backend && MIGRATE_ON_START=$(MIGRATE_ON_START) DATABASE_URL="$(DATABASE_URL)" $(GO) run ./cmd/server

be-lint:
	cd backend && $(GOBIN)/golangci-lint run

be-fmt:
	cd backend && $(GOBIN)/gofumpt -l -w .

be-tidy:
	cd backend && $(GO) mod tidy

smoke:
	./scripts/smoke.sh

# Com `flyctl` e `curl` falsos (ADR 01); roda no CI também.
deploy-gate-test:
	./scripts/deploy-gate-test.sh

next-version-test:
	./scripts/next-version-test.sh

api-docs:
	open http://localhost:8080/docs

# Útil para revisar mudanças de contrato no diff de um PR.
api-spec:
	curl -s http://localhost:8080/openapi.json | python3 -m json.tool > backend/openapi.json
	@echo "spec salva em backend/openapi.json"

# Todo link relativo aponta para arquivo que existe, toda #âncora existe no
# destino, e os arquivos lidos em toda sessão respeitam o teto de linhas.
docs-check:
	./scripts/check-docs-links.sh

# Identificador em inglês, prosa em português, contra uma baseline que só encolhe
# (scripts/lang-check/baseline.tsv). A primeira execução baixa o dicionário e monta
# o venv em .cache/lang-check/.
lang-check:
	./scripts/check-identifier-language.sh --self-test
	./scripts/check-identifier-language.sh $(if $(shell git rev-parse -q --verify origin/main),--touched origin/main)

# Depois de renomear: tira da baseline o que sumiu. Nunca acrescenta.
lang-check-shrink:
	./scripts/check-identifier-language.sh --shrink

# Os casos do caderno que esta branch pede para retestar, contando o que ainda não
# foi commitado. O job `rules` roda o mesmo no PR.
test-impact:
	cd backend && $(GO) run ./cmd/testimpact -base origin/main -worktree

ios-gen:
	cd ios && xcodegen generate

ios-build: ios-gen
	cd ios && xcodebuild -project Starter.xcodeproj -scheme Starter \
		-destination 'generic/platform=iOS Simulator' \
		-derivedDataPath DerivedData \
		CODE_SIGNING_ALLOWED=NO build

# O simulador sai do scripts/ios-sim.sh, o mesmo que o CI usa: um nome de aparelho
# cravado aqui amarraria o teste a um modelo que o runner pode não ter.
ios-test: ios-gen
	cd ios && xcodebuild -project Starter.xcodeproj -scheme Starter \
		-destination "platform=iOS Simulator,id=$$(../scripts/ios-sim.sh)" \
		-derivedDataPath DerivedData \
		CODE_SIGNING_ALLOWED=NO test

android-build:
	cd android && ./gradlew :app:assembleDebug

# O que o CI roda. O `android-build` **não** executa os testes.
android-test:
	cd android && ./gradlew :app:testDebugUnitTest

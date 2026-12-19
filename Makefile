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
        api-docs api-spec api-gen api-check docs-check lang-check lang-check-shrink test-impact \
        size-check size-check-shrink db-rehearse rename-test ios-gen ios-build ios-test \
        ios-strings ios-strings-check android-build android-test testflight github-setup

help:
	@echo "Backend:"
	@echo "  make compose-up       - starts Postgres 18 (port 5433) via docker compose"
	@echo "  make compose-down     - stops Postgres (keeps the volume)"
	@echo "  make be-run           - runs the local server (port 8080), migrating on boot"
	@echo "  make be-test          - tests with the race detector, against the local Postgres"
	@echo "  make be-lint          - golangci-lint"
	@echo "  make be-build, be-fmt, be-tidy"
	@echo "  make migrate-up       - applies pending migrations"
	@echo "  make migrate-down     - reverts the last migration"
	@echo "  make migrate-create name=<name> - creates the .up/.down.sql pair"
	@echo "  make sqlc-gen         - regenerates the sqlc code"
	@echo "  make sqlc-prepare     - prepares every generated query on the database (finds type errors)"
	@echo "  make smoke            - the API end to end via curl (server running)"
	@echo "  make api-docs         - opens the API docs (server running)"
	@echo "  make api-gen          - generates the models of both apps from the API"
	@echo "  make api-spec         - saves the OpenAPI spec to backend/openapi.json"
	@echo "iOS:"
	@echo "  make ios-gen, ios-build, ios-test"
	@echo "  make ios-strings      - collects the texts of the screens into the translation catalog"
	@echo "Android:"
	@echo "  make android-build, android-test"
	@echo "Rules and delivery:"
	@echo "  make docs-check       - doc links, anchors and length limits"
	@echo "  make size-check       - code files stay under 800 lines"
	@echo "  make db-rehearse      - copies the database, restores it and compares"
	@echo "  make lang-check       - identifiers, strings and file names in English"
	@echo "  make lang-check-shrink - removes already renamed names from the baseline"
	@echo "  make test-impact      - notebook cases this branch asks to retest"
	@echo "  make deploy-gate-test - the deploy gate, with fake flyctl and curl"
	@echo "  make next-version-test - the app version numbering"
	@echo "  make testflight       - uploads the app to TestFlight from this Mac"
	@echo "  make github-setup     - protects main and requires the checks"

compose-up:
	cd backend && docker compose up -d --wait

compose-down:
	cd backend && docker compose down

migrate-up:
	$(GOBIN)/migrate -path backend/migrations -database "$(DATABASE_URL)" up

migrate-down:
	$(GOBIN)/migrate -path backend/migrations -database "$(DATABASE_URL)" down 1

migrate-create:
	@test -n "$(name)" || (echo "usage: make migrate-create name=<descriptive_name>" && exit 1)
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

# O contrato em JSON, sem servidor nem banco.
api-spec:
	cd backend && $(GO) run ./cmd/openapi > openapi.json
	@echo "spec saved to backend/openapi.json"

# Os modelos dos dois apps, gerados do contrato (ADR 09). Mexeu na API, rode.
api-gen:
	./scripts/gen-models.py

api-check:
	./scripts/gen-models.py --check

# Todo link relativo aponta para arquivo que existe, toda #âncora existe no
# destino, e os arquivos lidos em toda sessão respeitam o teto de linhas.
docs-check:
	./scripts/check-docs-links.sh

# Arquivo de código tem teto de 800 linhas; os que já passavam só encolhem.
size-check:
	./scripts/check-file-size.py

size-check-shrink:
	./scripts/check-file-size.py --shrink

# Copia o banco, restaura numa base temporária e compara tabela por tabela.
db-rehearse:
	./scripts/db-backup.sh rehearse "$(DATABASE_URL)"

# Código em inglês (nome e texto), só comentário em português, contra uma baseline que só encolhe
# (scripts/lang-check/baseline.tsv). A primeira execução baixa o dicionário e monta
# o venv em .cache/lang-check/.
lang-check:
	./scripts/check-identifier-language.sh --self-test
	./scripts/check-identifier-language.sh $(if $(shell git rev-parse -q --verify origin/main),--touched origin/main)

# Depois de renomear: tira da baseline o que sumiu. Nunca acrescenta.
# Só existe no template: copia o projeto, troca os nomes e roda as regras na cópia.
rename-test:
	./scripts/rename-project-test.sh

lang-check-shrink:
	./scripts/check-identifier-language.sh --shrink

# Os casos do notebook que esta branch pede para retestar, contando o que ainda não
# foi commitado. O job `rules` roda o mesmo no PR.
test-impact:
	cd backend && $(GO) run ./cmd/testimpact -base origin/main -worktree

# Envia o app ao TestFlight deste Mac, sem o GitHub Actions (docs/going-live.md).
testflight:
	./scripts/testflight-local.sh

# A main protegida e os sete checks (docs/going-live.md). Uma vez por repositório.
github-setup:
	./scripts/setup-github.sh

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

# Os textos do iPhone no catálogo de tradução (ADR 11). Os dois leem o último build.
ios-strings:
	./scripts/ios-strings.py

ios-strings-check:
	./scripts/ios-strings.py --check

android-build:
	cd android && ./gradlew :app:assembleDebug

# O que o CI roda. O `android-build` **não** executa os testes.
android-test:
	cd android && ./gradlew :app:testDebugUnitTest

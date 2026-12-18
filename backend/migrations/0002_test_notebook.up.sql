-- O caderno de testes (ADR 03). O catálogo de casos **não**
-- mora aqui: é YAML versionado, embutido no binário (backend/testnotebook). O
-- banco guarda só o que muda numa rodada, e a chave do caso é o id do YAML —
-- por isso `case_id` é texto, sem FK.

-- A rodada: uma passada pelo caderno, com os builds que foram testados.
-- Rodada fechada é só leitura; o histórico fica para comparar.
CREATE TABLE test_runs (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name          text NOT NULL CHECK (length(btrim(name)) BETWEEN 1 AND 120),
    ios_build     text NOT NULL DEFAULT '' CHECK (length(ios_build) <= 60),
    android_build text NOT NULL DEFAULT '' CHECK (length(android_build) <= 60),
    opened_by     uuid REFERENCES users (id) ON DELETE SET NULL,
    opened_at     timestamptz NOT NULL DEFAULT now(),
    closed_by     uuid REFERENCES users (id) ON DELETE SET NULL,
    -- `closed_by` pode ficar nulo numa rodada fechada: a conta de quem fechou
    -- pode ter saído. Quem diz se está fechada é `closed_at`.
    closed_at     timestamptz
);

CREATE INDEX test_runs_opened_at ON test_runs (opened_at DESC);

-- A marca: (rodada, caso, plataforma, testador). Remarcar substitui — a
-- pergunta da página é "como está agora", não "o que foi dito antes".
--
-- `case_hash` é o hash do texto do caso no momento da marca (ADR 03 §1). Se o
-- caso mudou depois, a página diz "o caso mudou desde que você marcou", em vez
-- de herdar um aprovado de outro texto.
--
-- Erro sem comentário o banco recusa: é o comentário que diz o que se esperava
-- (ADR 03 §3), e a regra não pode depender de a tela lembrar.
CREATE TABLE test_results (
    run_id    uuid NOT NULL REFERENCES test_runs (id) ON DELETE CASCADE,
    case_id   text NOT NULL CHECK (case_id ~ '^[a-z0-9-]+\.[a-z0-9-]+$'),
    platform  text NOT NULL CHECK (platform IN ('ios', 'android', 'web')),
    tester_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    status    text NOT NULL CHECK (status IN ('passed', 'failed', 'blocked', 'case_issue')),
    comment   text NOT NULL DEFAULT '' CHECK (length(comment) <= 2000),
    case_hash text NOT NULL,
    marked_at timestamptz NOT NULL DEFAULT now(),
    -- Até três prints por marca; o limite mora aqui para não depender da tela.
    photo_urls text[] NOT NULL DEFAULT '{}'
        CONSTRAINT test_results_photo_limit CHECK (cardinality(photo_urls) <= 3),
    -- A fila do conserto automático (internal/testfix). Pedido sem despacho é
    -- marca pendente; o teto de 24h se conta por `fix_dispatched_at`.
    fix_requested_at  timestamptz,
    fix_dispatched_at timestamptz,
    PRIMARY KEY (run_id, case_id, platform, tester_id),
    CONSTRAINT test_results_failed_needs_comment
        CHECK (status NOT IN ('failed', 'case_issue') OR length(btrim(comment)) > 0)
);

-- A fila lê só as pendentes, e a contagem do teto só as despachadas.
CREATE INDEX test_results_fix_pending_idx ON test_results (fix_requested_at)
    WHERE fix_requested_at IS NOT NULL AND fix_dispatched_at IS NULL;
CREATE INDEX test_results_fix_dispatched_idx ON test_results (fix_dispatched_at)
    WHERE fix_dispatched_at IS NOT NULL;

-- Quando cada declaração de `backend/testnotebook/touched/` chegou a este banco
-- . O binário a traz embutida, e a subida grava a primeira vez que a
-- viu: como o deploy sai do merge, é a hora em que a mudança entrou. Marca
-- anterior a essa hora, num caso que a declaração cita, é "a retestar".
CREATE TABLE test_touched_seen (
    file          text PRIMARY KEY,
    cases         text[] NOT NULL,
    first_seen_at timestamptz NOT NULL DEFAULT now()
);

-- O código de uso único que leva quem tem a permissão do app ao site
-- (ADR 03 §4). Guarda-se o hash, nunca o código; vale 60 segundos e uma vez.
CREATE TABLE test_notebook_sign_in_codes (
    code_hash  bytea PRIMARY KEY,
    user_id    uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    expires_at timestamptz NOT NULL,
    used_at    timestamptz
);

CREATE INDEX test_notebook_sign_in_codes_user ON test_notebook_sign_in_codes (user_id);

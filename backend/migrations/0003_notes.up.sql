-- A fatia de exemplo: avisos. Leitura pública, escrita de quem tem **Publicar**.
-- Apague-a (ou troque por cima) quando a primeira fatia de verdade existir.
CREATE TABLE notes (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    author_id  uuid REFERENCES users (id) ON DELETE SET NULL,
    title      text NOT NULL CHECK (length(btrim(title)) BETWEEN 1 AND 120),
    body       text NOT NULL DEFAULT '' CHECK (length(body) <= 4000),
    created_at timestamptz NOT NULL DEFAULT now()
);

-- A paginação é por (created_at, id), decrescente: ver internal/api/cursor.go.
CREATE INDEX notes_created_at ON notes (created_at DESC, id DESC);

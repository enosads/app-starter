-- Notificações push (ADR 14): os aparelhos e a fila de envio.
CREATE TABLE devices (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id      uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    -- Único por token, e não por pessoa: o aparelho que troca de conta troca de dono aqui, e a
    -- conta antiga para de receber nele.
    token        text NOT NULL UNIQUE,
    platform     text NOT NULL CHECK (platform IN ('ios', 'android')),
    -- Em qual servidor da Apple este token vale, descoberto no primeiro envio.
    apns_env     text CHECK (apns_env IN ('production', 'sandbox')),
    last_seen_at timestamptz NOT NULL DEFAULT now(),
    created_at   timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX devices_user ON devices (user_id);

-- Uma linha por aparelho. Entregue, a linha some: a tabela é só o trabalho pendente.
CREATE TABLE push_queue (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    device_id       uuid NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
    title           text NOT NULL,
    body            text NOT NULL,
    -- A tela que o toque abre. O conteúdo ela busca na API.
    screen          text NOT NULL,
    attempts        int NOT NULL DEFAULT 0,
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    created_at      timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX push_queue_due ON push_queue (next_attempt_at);
CREATE INDEX push_queue_device ON push_queue (device_id);

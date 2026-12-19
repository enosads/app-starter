-- A pessoa prova que o e-mail é dela digitando um código (ADR 12). Nulo = ainda não provou.
ALTER TABLE users ADD COLUMN email_verified_at timestamptz;

CREATE TABLE email_confirmations (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id    uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    code_hash  bytea NOT NULL,
    expires_at timestamptz NOT NULL,
    attempts   int NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now()
);

-- Um código vivo por conta: pedir outro substitui o anterior.
CREATE UNIQUE INDEX email_confirmations_user ON email_confirmations (user_id);

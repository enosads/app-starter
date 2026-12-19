-- Entrar com Google e Apple (ADR 15). A conta é uma só: a identidade é mais uma porta para ela.
CREATE TYPE auth_provider AS ENUM ('google', 'apple');

CREATE TABLE auth_identities (
    provider   auth_provider NOT NULL,
    -- O `sub` do provedor: não muda quando a pessoa troca de e-mail.
    subject    text NOT NULL,
    user_id    uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (provider, subject)
);

CREATE INDEX auth_identities_user ON auth_identities (user_id);

-- As falhas dos apps (ADR 16), já somadas: uma linha por falha, e não por aparelho. Nada aqui diz de
-- quem foi.
CREATE TABLE app_crashes (
    fingerprint   bytea PRIMARY KEY,
    platform      text NOT NULL,
    app_version   text NOT NULL,
    -- O sistema do último relato.
    system        text NOT NULL,
    title         text NOT NULL,
    stack         text NOT NULL,
    times         integer NOT NULL DEFAULT 1,
    first_seen_at timestamptz NOT NULL DEFAULT now(),
    last_seen_at  timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX app_crashes_last_seen ON app_crashes (last_seen_at DESC);

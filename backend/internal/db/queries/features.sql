-- As bandeiras de recurso. A leitura viaja dentro do `GET /v1/app`, que o app já
-- busca no boot: uma rota própria seria uma segunda ida ao servidor.

-- name: ListFeatureFlags :many
-- Chave que ninguém gravou **não aparece**, e é isso que faz o cliente cair no
-- valor de fábrica. Devolver `false` para a ausente seria decidir por ele.
SELECT * FROM feature_flags ORDER BY key;

-- name: UpsertFeatureFlag :one
INSERT INTO feature_flags (key, enabled, updated_by)
VALUES ($1, $2, $3)
ON CONFLICT (key) DO UPDATE
SET enabled    = EXCLUDED.enabled,
    updated_by = EXCLUDED.updated_by,
    updated_at = now()
RETURNING *;

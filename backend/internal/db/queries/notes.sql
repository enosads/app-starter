-- A fatia de exemplo (avisos).

-- name: CreateNote :one
INSERT INTO notes (author_id, title, body)
VALUES (sqlc.arg(author_id), sqlc.arg(title), sqlc.arg(body))
RETURNING *;

-- name: ListNotes :many
-- Da mais nova para a mais velha, por cursor (created_at, id). Pede-se uma linha
-- a mais que a página para saber se há próxima.
SELECT * FROM notes
WHERE (created_at, id) < (sqlc.arg(before_at)::timestamptz, sqlc.arg(before_id)::uuid)
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg(page_limit)::int;

-- name: DeleteNote :execrows
DELETE FROM notes WHERE id = sqlc.arg(id);

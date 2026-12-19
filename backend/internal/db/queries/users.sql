-- name: CreateUser :one
INSERT INTO users (name, email, password_hash)
VALUES ($1, $2, $3)
RETURNING *;

-- name: GetUserByEmail :one
SELECT * FROM users
WHERE email = $1 AND deleted_at IS NULL;

-- name: GetUserByID :one
SELECT * FROM users
WHERE id = $1 AND deleted_at IS NULL;

-- name: UpdatePassword :exec
UPDATE users
SET password_hash = $2, updated_at = now()
WHERE id = $1 AND deleted_at IS NULL;

-- name: DropPassword :exec
UPDATE users
SET password_hash = NULL, updated_at = now()
WHERE id = $1;

-- name: UpdateProfile :one
UPDATE users
SET name = $2, photo_key = $3, updated_at = now()
WHERE id = $1 AND deleted_at IS NULL
RETURNING *;

-- name: AnonymizeUser :exec
-- Excluir conta anonimiza em vez de apagar: o que a pessoa escreveu continua
-- tendo um autor, sem dado pessoal nenhum.
UPDATE users
SET name          = 'Deleted account',
    email         = 'deleted+' || id || '@deleted.invalid',
    password_hash = NULL,
    photo_key     = NULL,
    email_verified_at = NULL,
    deleted_at    = now(),
    updated_at    = now()
WHERE id = $1 AND deleted_at IS NULL;

-- name: DeleteUserRoles :exec
DELETE FROM user_roles WHERE user_id = $1;

-- name: ListAccounts :many
-- A busca da administração. `strpos`, e não `ILIKE`: o `_` e o `%` digitados são texto comum.
SELECT sqlc.embed(u),
       ARRAY(SELECT r.role::text FROM user_roles r WHERE r.user_id = u.id ORDER BY 1)::text[] AS roles
FROM users u
WHERE u.deleted_at IS NULL
  AND (strpos(lower(u.name), lower(sqlc.arg(query)::text)) > 0
       OR strpos(lower(u.email::text), lower(sqlc.arg(query)::text)) > 0)
  AND (u.created_at, u.id) < (sqlc.arg(before_at)::timestamptz, sqlc.arg(before_id)::uuid)
ORDER BY u.created_at DESC, u.id DESC
LIMIT sqlc.arg(page_limit)::int;

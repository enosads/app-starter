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

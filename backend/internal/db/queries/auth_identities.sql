-- name: GetUserByIdentity :one
SELECT u.* FROM users u
JOIN auth_identities i ON i.user_id = u.id
WHERE i.provider = $1 AND i.subject = $2 AND u.deleted_at IS NULL;

-- name: CreateAuthIdentity :exec
INSERT INTO auth_identities (provider, subject, user_id)
VALUES ($1, $2, $3);

-- name: DeleteUserAuthIdentities :exec
DELETE FROM auth_identities WHERE user_id = $1;

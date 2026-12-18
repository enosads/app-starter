-- name: ListUserRoles :many
SELECT role FROM user_roles WHERE user_id = $1;

-- name: GrantUserRole :exec
-- Usada só pela rota de promoção de desenvolvimento. Em produção, a primeira
-- permissão é concedida por SQL (README); a tela de gestão é uma fatia sua.
INSERT INTO user_roles (user_id, role)
VALUES ($1, $2)
ON CONFLICT DO NOTHING;

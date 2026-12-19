-- name: SaveDevice :exec
INSERT INTO devices (user_id, token, platform)
VALUES ($1, $2, $3)
ON CONFLICT (token) DO UPDATE
SET user_id = EXCLUDED.user_id, platform = EXCLUDED.platform, last_seen_at = now();

-- name: DeleteUserDevice :exec
-- O `user_id` impede que uma conta apague o aparelho de outra.
DELETE FROM devices WHERE token = $1 AND user_id = $2;

-- name: DeleteUserDevices :exec
DELETE FROM devices WHERE user_id = $1;

-- name: DeleteDevice :exec
DELETE FROM devices WHERE id = $1;

-- name: SetDeviceAPNsEnv :exec
UPDATE devices SET apns_env = $2 WHERE id = $1;

-- name: QueuePushForEveryone :execrows
-- Todos os aparelhos, menos os de quem escreveu: ninguém precisa ser avisado do que fez.
INSERT INTO push_queue (device_id, title, body, screen)
SELECT d.id, sqlc.arg(title), sqlc.arg(body), sqlc.arg(screen)
FROM devices d
WHERE d.user_id <> sqlc.arg(author_id)
  AND d.platform = ANY (sqlc.arg(platforms)::text[]);

-- name: ClaimPushes :many
-- Pegar já marca a próxima tentativa, dobrando a espera a cada uma. Quem falha, ou cai no meio,
-- não precisa gravar mais nada: a linha volta sozinha.
UPDATE push_queue q
SET attempts = q.attempts + 1,
    next_attempt_at = now() + interval '30 seconds' * power(2, q.attempts)
FROM devices d
WHERE d.id = q.device_id
  AND q.id IN (
      SELECT p.id FROM push_queue p
      WHERE p.next_attempt_at <= now()
      ORDER BY p.next_attempt_at
      LIMIT sqlc.arg(batch)
      FOR UPDATE SKIP LOCKED
  )
RETURNING q.id, q.device_id, q.title, q.body, q.screen, q.attempts, d.token, d.platform, d.apns_env;

-- name: DeletePush :exec
DELETE FROM push_queue WHERE id = $1;

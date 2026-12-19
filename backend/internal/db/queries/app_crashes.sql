-- name: CountAgainAppCrash :execrows
UPDATE app_crashes
SET times = times + 1, last_seen_at = now(), system = $2
WHERE fingerprint = $1;

-- name: SaveNewAppCrash :execrows
-- O teto por dia existe porque a rota é aberta: sem ele, qualquer um encheria a tabela e tocaria o
-- alarme a cada relato inventado.
INSERT INTO app_crashes (fingerprint, platform, app_version, system, title, stack)
SELECT sqlc.arg(fingerprint), sqlc.arg(platform), sqlc.arg(app_version), sqlc.arg(system), sqlc.arg(title), sqlc.arg(stack)
WHERE (SELECT count(*) FROM app_crashes WHERE first_seen_at > now() - interval '1 day') < sqlc.arg(daily_limit)::int
ON CONFLICT (fingerprint) DO UPDATE SET times = app_crashes.times + 1, last_seen_at = now();

-- name: ListAppCrashes :many
SELECT * FROM app_crashes
ORDER BY last_seen_at DESC, fingerprint
LIMIT $1;

-- name: DeleteOldAppCrashes :execrows
DELETE FROM app_crashes WHERE last_seen_at < now() - interval '90 days';

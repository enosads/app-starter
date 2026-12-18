-- O caderno de testes (ADR 03). Os casos são YAML embutido; aqui
-- moram só as rodadas, as marcas, a chegada das declarações de reteste e os
-- códigos de entrada.

-- name: CreateTestRun :one
INSERT INTO test_runs (name, ios_build, android_build, opened_by)
VALUES (sqlc.arg(name), sqlc.arg(ios_build), sqlc.arg(android_build), sqlc.arg(opened_by))
RETURNING *;

-- name: GetTestRun :one
SELECT * FROM test_runs WHERE id = sqlc.arg(id);

-- name: ListTestRuns :many
-- A mais recente primeiro, com as contagens de marca para a lista caber numa
-- tela sem abrir cada rodada.
SELECT r.*,
       count(m.*) FILTER (WHERE m.status = 'passed')::int  AS passed,
       count(m.*) FILTER (WHERE m.status = 'failed')::int  AS failed,
       count(m.*) FILTER (WHERE m.status = 'blocked')::int AS blocked,
       count(m.*) FILTER (WHERE m.status = 'case_issue')::int AS case_issues
FROM test_runs r
LEFT JOIN test_results m ON m.run_id = r.id
GROUP BY r.id
ORDER BY r.opened_at DESC
LIMIT 100;

-- name: CloseTestRun :one
-- Fechar duas vezes não sobrescreve quem fechou: o WHERE só pega a aberta, e a
-- linha que não volta é o 409 do handler.
UPDATE test_runs SET closed_at = now(), closed_by = sqlc.arg(closed_by)
WHERE id = sqlc.arg(id) AND closed_at IS NULL
RETURNING *;

-- name: UpsertTestResult :one
-- A rodada aberta entra no WHERE do INSERT ... SELECT: marcar numa rodada que
-- fechou entre a leitura e a escrita não passa, e nenhuma linha volta.
--
-- `photo_urls` nulo **mantém** as fotos da marca anterior: remarcar o erro com
-- um comentário melhor não pode apagar o print. `previous_status` vem do CTE,
-- que enxerga a linha antes da escrita — é ele que decide se a passagem para
-- erro avisa o coordenador (só a passagem avisa).
WITH prev AS (
    SELECT p.status FROM test_results p
    WHERE p.run_id = sqlc.arg(run_id) AND p.case_id = sqlc.arg(case_id)
      AND p.platform = sqlc.arg(platform) AND p.tester_id = sqlc.arg(tester_id)
)
INSERT INTO test_results (run_id, case_id, platform, tester_id, status, comment, case_hash, photo_urls,
                          fix_requested_at)
SELECT r.id, sqlc.arg(case_id), sqlc.arg(platform), sqlc.arg(tester_id),
       sqlc.arg(status), sqlc.arg(comment), sqlc.arg(case_hash),
       COALESCE(sqlc.narg(photo_urls)::text[], '{}'),
       CASE WHEN sqlc.arg(status)::text IN ('failed', 'case_issue') THEN now() END
FROM test_runs r
WHERE r.id = sqlc.arg(run_id) AND r.closed_at IS NULL
ON CONFLICT (run_id, case_id, platform, tester_id) DO UPDATE
SET status = EXCLUDED.status, comment = EXCLUDED.comment,
    case_hash = EXCLUDED.case_hash, marked_at = now(),
    photo_urls = CASE WHEN sqlc.narg(photo_urls)::text[] IS NULL
                      THEN test_results.photo_urls ELSE EXCLUDED.photo_urls END,
    -- A fila do conserto: só a **passagem** para erro ou "caso a
    -- revisar" pede conserto; remarcar o mesmo erro mantém o pedido como está.
    -- Sair desses dois estados apaga o pedido, pendente ou não.
    fix_requested_at = CASE
        WHEN EXCLUDED.status NOT IN ('failed', 'case_issue') THEN NULL
        WHEN test_results.status IS DISTINCT FROM EXCLUDED.status THEN now()
        ELSE test_results.fix_requested_at END,
    fix_dispatched_at = CASE
        WHEN EXCLUDED.status NOT IN ('failed', 'case_issue') THEN NULL
        WHEN test_results.status IS DISTINCT FROM EXCLUDED.status THEN NULL
        ELSE test_results.fix_dispatched_at END
RETURNING test_results.run_id, test_results.case_id, test_results.platform,
          test_results.tester_id, test_results.status, test_results.comment,
          test_results.marked_at, test_results.photo_urls,
          COALESCE((SELECT status FROM prev), '')::text AS previous_status;

-- name: ListTestResults :many
SELECT m.*, u.name AS tester_name
FROM test_results m
JOIN users u ON u.id = m.tester_id
WHERE m.run_id = sqlc.arg(run_id)
ORDER BY m.case_id, m.platform, m.marked_at DESC;

-- name: ListPreviousTestResults :many
-- O veredito que vinha de antes: para cada caso e plataforma, a marca **de quem
-- está testando** na rodada anterior a esta mais recente que chegou a marcá-lo.
-- Não é só "a rodada de antes": uma rodada parcial não pode apagar o que a
-- anterior sabia. Marca de outro testador não entra: cada um parte do seu.
WITH this_run AS (
    SELECT t.opened_at FROM test_runs t WHERE t.id = sqlc.arg(run_id)
), last_run AS (
    SELECT DISTINCT ON (p.case_id, p.platform) p.case_id, p.platform, p.run_id
    FROM test_results p
    JOIN test_runs r ON r.id = p.run_id
    JOIN this_run ON r.opened_at < this_run.opened_at
    WHERE p.tester_id = sqlc.arg(tester_id)
    ORDER BY p.case_id, p.platform, r.opened_at DESC
)
SELECT m.case_id, m.platform, m.status, m.comment, m.marked_at,
       r.name AS run_name, u.name AS tester_name
FROM last_run l
JOIN test_results m ON m.run_id = l.run_id AND m.case_id = l.case_id AND m.platform = l.platform
                   AND m.tester_id = sqlc.arg(tester_id)
JOIN test_runs r ON r.id = m.run_id
JOIN users u ON u.id = m.tester_id
ORDER BY m.case_id, m.platform, m.marked_at DESC;

-- name: RecordTouchedSeen :exec
-- A primeira vez que este banco viu a declaração. Subir de novo não move a
-- data: ela é a hora em que a mudança chegou, não a do último boot.
INSERT INTO test_touched_seen (file, cases)
VALUES (sqlc.arg(file), sqlc.arg(cases)::text[])
ON CONFLICT (file) DO NOTHING;

-- name: ListTouchedSeen :many
SELECT * FROM test_touched_seen ORDER BY first_seen_at;

-- name: CreateTestSignInCode :exec
INSERT INTO test_notebook_sign_in_codes (code_hash, user_id, expires_at)
VALUES (sqlc.arg(code_hash), sqlc.arg(user_id), sqlc.arg(expires_at));

-- name: ConsumeTestSignInCode :one
-- Uso único e prazo no mesmo UPDATE: dois navegadores trocando o mesmo código
-- ao mesmo tempo, só um recebe a linha. Quem chama é a página de entrada.
UPDATE test_notebook_sign_in_codes SET used_at = now()
WHERE code_hash = sqlc.arg(code_hash) AND used_at IS NULL AND expires_at > now()
RETURNING user_id;

-- name: DeleteExpiredTestSignInCodes :exec
DELETE FROM test_notebook_sign_in_codes
WHERE user_id = sqlc.arg(user_id) AND (used_at IS NOT NULL OR expires_at <= now());

-- name: ClaimNextTestFix :one
-- Reivindica a marca pendente mais antiga **se** o teto das últimas 24h deixa:
-- marca e devolve numa instrução só, e a marca em `fix_dispatched_at` é o que
-- torna o worker idempotente. `spacing` é o intervalo mínimo desde o último
-- despacho (`spaced_since` = agora menos o intervalo): o workflow tem um grupo de concorrência que guarda só **um** run
-- na fila, e um terceiro pedido substituiria o segundo em silêncio.
-- Erro e "caso a revisar" só: uma marca que já voltou a aprovado não conserta nada.
WITH next AS (
    SELECT m.run_id, m.case_id, m.platform, m.tester_id
    FROM test_results m
    WHERE m.fix_requested_at IS NOT NULL AND m.fix_dispatched_at IS NULL
      AND m.status IN ('failed', 'case_issue')
      AND (SELECT count(*) FROM test_results d
           WHERE d.fix_dispatched_at >= sqlc.arg(window_since)::timestamptz)
          < sqlc.arg(daily_cap)::int
      AND NOT EXISTS (SELECT 1 FROM test_results d
                      WHERE d.fix_dispatched_at > sqlc.arg(spaced_since)::timestamptz)
    ORDER BY m.fix_requested_at, m.run_id, m.case_id, m.platform
    LIMIT 1
    FOR UPDATE SKIP LOCKED
)
UPDATE test_results t SET fix_dispatched_at = sqlc.arg(now)::timestamptz
FROM next, test_runs r
WHERE t.run_id = next.run_id AND t.case_id = next.case_id
  AND t.platform = next.platform AND t.tester_id = next.tester_id
  AND r.id = t.run_id
RETURNING t.run_id, t.case_id, t.platform, t.tester_id, t.status, t.comment, t.photo_urls,
          t.case_hash, r.name AS run_name, r.ios_build, r.android_build;

-- name: ReleaseTestFix :exec
-- Desfaz a reivindicação quando o GitHub recusou o despacho: a marca volta à
-- fila e a próxima passada tenta de novo.
UPDATE test_results SET fix_dispatched_at = NULL
WHERE run_id = sqlc.arg(run_id) AND case_id = sqlc.arg(case_id)
  AND platform = sqlc.arg(platform) AND tester_id = sqlc.arg(tester_id)
  AND fix_dispatched_at IS NOT NULL;

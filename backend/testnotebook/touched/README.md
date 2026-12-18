# Os casos que cada PR pede para retestar

Um arquivo YAML por PR, com nome livre (o da branch serve), que o próprio PR acrescenta. Dois PRs
abertos ao mesmo tempo nunca brigam pelo mesmo arquivo, e os que ficam são o histórico do que cada
mudança pediu para retestar. O desenho está na ADR 03
([`docs/adr/03-test-notebook.md`](../../../docs/adr/03-test-notebook.md)).

```yaml
cases:
  - notes.publish   # um caso
  - notes.*                  # a aba inteira
note: O título do aviso agora aceita 120 caracteres.
```

No PR, o job `rules` lista os casos declarados e as abas cujo código o diff toca (os
`paths:` de cada aba). Id que não existe reprova; aba tocada e não declarada só avisa. Para ver
antes de abrir o PR, da pasta `backend/`: `go run ./cmd/testimpact -base origin/main -worktree`.

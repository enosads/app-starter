// Comando testimpact diz quais casos do test notebook um PR pede para
// retestar.
//
// Ele cruza duas fontes: a **declaração** do autor, um YAML em
// backend/testnotebook/touched/ que o próprio PR acrescenta, e a **sugestão**
// automática, as abas cujos `paths:` casam com os arquivos do diff. A
// declaração com id errado reprova; aba tocada que a declaração não cita, ou
// PR que toca aba sem declarar nada, só avisa — o autor sabe melhor do que o
// glob se a mudança é visível.
//
// Uso (da pasta backend/): go run ./cmd/testimpact -base origin/main [-worktree]
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/enosads/app-starter/backend/testnotebook"
)

func main() {
	base := flag.String("base", "origin/main", "the ref the PR is compared to")
	worktree := flag.Bool("worktree", false, "also counts what is not committed yet (to check before opening the PR)")
	flag.Parse()
	code, err := run(*base, *worktree, os.Stdout)
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, "testimpact:", err)
		os.Exit(2)
	}
	os.Exit(code)
}

func git(args ...string) (string, error) {
	out, err := exec.Command("git", args...).Output()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			return "", fmt.Errorf("git %s: %s", strings.Join(args, " "), ee.Stderr)
		}
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

func run(base string, worktree bool, stdout io.Writer) (int, error) {
	root, err := git("rev-parse", "--show-toplevel")
	if err != nil {
		return 0, err
	}
	// O ponto em que o PR saiu da base: é contra ele que diff e catálogo antigo
	// se comparam, para o que entrou na base depois não contar como do PR.
	mergeBase, err := git("-C", root, "merge-base", base, "HEAD")
	if err != nil {
		return 0, err
	}
	diffArgs := []string{"-C", root, "diff", "--name-only", mergeBase, "HEAD"}
	if worktree {
		// Sem o HEAD: o que ainda não foi commitado conta junto.
		diffArgs = diffArgs[:len(diffArgs)-1]
	}
	diff, err := git(diffArgs...)
	if err != nil {
		return 0, err
	}
	var changed []string
	if diff != "" {
		changed = strings.Split(diff, "\n")
	}
	if worktree {
		untracked, err := git("-C", root, "ls-files", "--others", "--exclude-standard")
		if err != nil {
			return 0, err
		}
		if untracked != "" {
			changed = append(changed, strings.Split(untracked, "\n")...)
		}
	}
	catalog, err := testnotebook.Load()
	if err != nil {
		return 0, err
	}

	var report strings.Builder
	w := func(format string, args ...any) { fmt.Fprintf(&report, format+"\n", args...) }
	status := 0
	var warnings []string

	declared := map[string]bool{}
	var cases []testnotebook.Case
	var files []string
	for _, f := range changed {
		if filepath.Dir(f) != testnotebook.TouchedDir || filepath.Ext(f) != ".yaml" {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(root, f))
		if os.IsNotExist(err) {
			continue // apagada pelo PR
		}
		if err != nil {
			return 0, err
		}
		files = append(files, f)
		d, err := testnotebook.ParseTouched(raw)
		if err == nil {
			var resolved []testnotebook.Case
			resolved, err = catalog.Resolve(d.Cases)
			cases = append(cases, resolved...)
		}
		if err != nil {
			status = 1
			_, _ = fmt.Fprintf(stdout, "::error file=%s::%s\n", f, strings.ReplaceAll(err.Error(), "\n", "; "))
			w("**%s** is not valid: %s\n", f, err)
		}
	}
	slices.SortStableFunc(cases, func(a, b testnotebook.Case) int { return strings.Compare(a.ID, b.ID) })
	cases = slices.CompactFunc(cases, func(a, b testnotebook.Case) bool { return a.ID == b.ID })
	for _, k := range cases {
		declared[strings.SplitN(k.ID, ".", 2)[0]] = true
	}

	baseCatalog, err := catalogAt(root, mergeBase)
	if err != nil {
		return 0, err
	}
	rewritten := catalog.ChangedCases(baseCatalog)

	suggested := catalog.FeaturesTouching(changed)
	w("## Test notebook: what this PR asks to retest\n")
	if len(files) == 0 {
		w("No declaration in `%s/`.\n", testnotebook.TouchedDir)
	} else {
		w("Declared in %s:\n", "`"+strings.Join(files, "`, `")+"`")
		for _, k := range cases {
			w("- `%s` — %s (%s)", k.ID, k.Title, joinPlatforms(k.Platforms))
		}
		w("")
	}
	if len(rewritten) > 0 {
		w("New cases, or cases whose text changed (they ask for a retest on their own, no declaration needed):")
		for _, k := range rewritten {
			w("- `%s` — %s (%s)", k.ID, k.Title, joinPlatforms(k.Platforms))
		}
		w("")
	}
	if len(suggested) == 0 {
		w("The diff does not touch the code of any tab.")
	} else {
		w("Tabs whose code the diff touches: %s.", "`"+strings.Join(suggested, "`, `")+"`")
		var missing []string
		for _, f := range suggested {
			if !declared[f] {
				missing = append(missing, f)
			}
		}
		if len(missing) > 0 {
			msg := fmt.Sprintf("the diff touches %s and the declaration names no case from those tabs", strings.Join(missing, ", "))
			if len(files) == 0 {
				msg = fmt.Sprintf("the diff touches %s and the PR does not declare what to retest (create a YAML in %s)", strings.Join(missing, ", "), testnotebook.TouchedDir)
			}
			warnings = append(warnings, msg)
		}
	}
	for _, m := range warnings {
		_, _ = fmt.Fprintf(stdout, "::warning::%s\n", m)
		w("\n⚠️ %s.", m)
	}

	_, _ = fmt.Fprint(stdout, report.String())
	if summary := os.Getenv("GITHUB_STEP_SUMMARY"); summary != "" {
		if f, err := os.OpenFile(summary, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0o644); err == nil {
			_, _ = f.WriteString(report.String())
			_ = f.Close()
		}
	}
	return status, nil
}

// catalogAt lê o catálogo como ele era na ref, para comparar o texto dos
// casos. Base sem catálogo é um catálogo vazio.
func catalogAt(root, ref string) (testnotebook.Catalog, error) {
	dir := "backend/testnotebook/cases"
	names, err := git("-C", root, "ls-tree", "--name-only", ref+":"+dir)
	if err != nil {
		return testnotebook.Catalog{}, nil
	}
	files := map[string][]byte{}
	for _, name := range strings.Split(names, "\n") {
		if filepath.Ext(name) != ".yaml" {
			continue
		}
		raw, err := git("-C", root, "show", ref+":"+dir+"/"+name)
		if err != nil {
			return testnotebook.Catalog{}, err
		}
		files[name] = []byte(raw)
	}
	return testnotebook.LoadFiles(files)
}

func joinPlatforms(ps []testnotebook.Platform) string {
	names := map[testnotebook.Platform]string{"ios": "iOS", "android": "Android", "web": "Web"}
	var out []string
	for _, p := range ps {
		out = append(out, names[p])
	}
	return strings.Join(out, " · ")
}

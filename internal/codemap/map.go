// Package codemap reports static relationships for source files at a Git ref.
package codemap

import (
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/loktrishal-05/proofmemory/internal/gate"
	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/run"
	"github.com/loktrishal-05/proofmemory/internal/store"
)

var extensions = []string{".js", ".mjs", ".cjs", ".jsx", ".ts", ".mts", ".cts", ".tsx"}

const space = "\t-\r " + `\p{Zs}\x{2028}\x{2029}\x{feff}`

var (
	tokens   = regexp.MustCompile(`//[^\r\n]*|/\*(?s:.*?)\*/|"(?:\\(?s:.)|[^"\\])*"|'(?:\\(?s:.)|[^'\\])*'|\x60(?:\\(?s:.)|[^\x60\\])*\x60|[\w$]+|[^` + space + `]`)
	relative = regexp.MustCompile("^['\"]\\.\\.?(?:/|['\"]$)")
)

type CoveringReceipt struct {
	ID      string `json:"id"`
	RuleKey string `json:"ruleKey"`
	Status  string `json:"status"`
}

type Result struct {
	File      string            `json:"file"`
	Ref       string            `json:"ref"`
	Imports   []string          `json:"imports"`
	Importers []string          `json:"importers"`
	Tests     []string          `json:"tests"`
	Receipts  []CoveringReceipt `json:"receipts"`
	Note      string            `json:"note"`
}

func isSource(name string) bool {
	base := path.Base(name)
	dot := strings.LastIndexByte(base, '.')
	return dot > 0 && slices.Contains(extensions, base[dot:])
}

func specifiers(source string) []string {
	code := tokens.FindAllString(source, -1)
	code = slices.DeleteFunc(code, func(token string) bool {
		return strings.HasPrefix(token, "//") || strings.HasPrefix(token, "/*")
	})
	var imports []string
	for i, token := range code {
		if i == 0 || !relative.MatchString(token) || strings.Contains(token, "\\") {
			continue
		}
		previous := code[i-1]
		require := previous == "(" && i >= 2 && code[i-2] == "require" &&
			(i < 3 || code[i-3] != ".") && i+1 < len(code) && code[i+1] == ")"
		if previous == "import" || previous == "from" || require {
			imports = append(imports, token[1:len(token)-1])
		}
	}
	return imports
}

func resolveImport(files map[string]bool, from, specifier string) string {
	name := path.Join(path.Dir(from), specifier)
	// Node's posix.join preserves a trailing directory separator.
	if strings.HasSuffix(specifier, "/") && !strings.HasSuffix(name, "/") {
		name += "/"
	}
	if files[name] {
		return name
	}
	index := path.Join(name, "index")
	bases := []string{name, index}
	part := specifier[strings.LastIndexByte(specifier, '/')+1:]
	if part == "." || part == ".." {
		bases = []string{index}
	}
	match := ""
	for _, base := range bases {
		for _, ext := range extensions {
			candidate := base + ext
			if files[candidate] {
				if match != "" {
					return ""
				}
				match = candidate
			}
		}
	}
	return match
}

func CodeMap(repo, input, ref string) (Result, error) {
	file, err := gate.NormalPath(strings.ReplaceAll(input, "\\", "/"))
	if err != nil {
		return Result{}, err
	}
	if !isSource(file) {
		return Result{}, &gate.InvalidInput{Message: "Expected a JavaScript or TypeScript file"}
	}
	commit, err := run.ResolveCommit(repo, ref)
	if err != nil {
		return Result{}, err
	}
	tree, err := run.Git(repo, []string{"ls-tree", "-rz", commit}, nil)
	if err != nil {
		return Result{}, err
	}
	files := map[string]bool{}
	var sources []string
	for _, entry := range strings.Split(tree, "\x00") {
		if !strings.HasPrefix(entry, "100") {
			continue
		}
		name := entry[strings.IndexByte(entry, '\t')+1:]
		if !files[name] && isSource(name) {
			sources = append(sources, name)
		}
		files[name] = true
	}
	if !files[file] {
		return Result{}, &gate.InvalidInput{Message: "File not found at " + ref + ": " + file}
	}

	targets, err := run.MapLimit(sources, func(name string) ([]string, error) {
		source, err := run.Git(repo, []string{"cat-file", "blob", commit + ":" + name}, nil)
		if err != nil {
			return nil, err
		}
		var resolved []string
		for _, specifier := range specifiers(source) {
			target := resolveImport(files, name, specifier)
			if target != "" {
				resolved = append(resolved, target)
			}
		}
		return resolved, nil
	})
	if err != nil {
		return Result{}, err
	}
	imports := []string{}
	importers := []string{}
	for i, name := range sources {
		if name == file {
			imports = append(imports, targets[i]...)
		}
		if slices.Contains(targets[i], file) {
			importers = append(importers, name)
		}
	}
	slices.SortFunc(imports, jsjson.Compare)
	slices.SortFunc(importers, jsjson.Compare)
	tests := []string{}
	for _, caller := range importers {
		if gate.IsTest(strings.TrimSuffix(caller, "x")) {
			tests = append(tests, caller)
		}
	}
	history, err := store.ReceiptsOrdered(repo)
	if err != nil {
		return Result{}, err
	}
	covering := []CoveringReceipt{}
	for _, state := range history {
		paths, _ := state.Receipt.Get("paths").([]any)
		for _, value := range paths {
			path, ok := value.(string)
			if ok && gate.MatchesPath([]string{path}, file) {
				covering = append(covering, CoveringReceipt{state.Receipt.String("id"), state.Receipt.String("ruleKey"), state.Status})
				break
			}
		}
	}
	return Result{
		File: file, Ref: ref, Imports: slices.Compact(imports), Importers: importers, Tests: tests, Receipts: covering,
		Note: "Incomplete: misses dynamic imports, computed paths and aliases. Status comes from the ledger, without replay.",
	}, nil
}

package parity

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/loktrishal-05/proofmemory/internal/jsjson"
)

func TestPluginsUseSharedSkillAndCallerRepository(t *testing.T) {
	root := benchRepoRoot(t)
	read := func(path string) *jsjson.Object {
		return parse(t, cliReadFile(t, filepath.Join(root, path))).(*jsjson.Object)
	}
	claudeEntry := read(".claude-plugin/marketplace.json").Get("plugins").([]any)[0].(*jsjson.Object)
	codexEntry := read(".agents/plugins/marketplace.json").Get("plugins").([]any)[0].(*jsjson.Object)
	compareJSON(t, claudeEntry.Get("source"), "./")
	compareJSON(t, codexEntry.Get("source"), jsjson.New("source", "local", "path", "./"))
	compareJSON(t, codexEntry.Get("policy").(*jsjson.Object).Get("installation"), "AVAILABLE")
	claude := read(".claude-plugin/plugin.json")
	codex := read(".codex-plugin/plugin.json")
	version := read("package.json").String("version")
	for _, pair := range [][2]*jsjson.Object{{claudeEntry, claude}, {codexEntry, codex}} {
		if pair[0].String("name") != "proofmemory" || pair[1].String("name") != "proofmemory" ||
			version == "" || pair[1].String("version") != version {
			t.Fatalf("unexpected plugin name or version: %v", pair)
		}
	}
	if codex.String("skills") != "./skills/" {
		t.Fatalf("Codex skill path = %q", codex.String("skills"))
	}
	skill := cliReadFile(t, filepath.Join(root, codex.String("skills"), "proofmemory", "SKILL.md"))
	if !regexp.MustCompile("^---\r?\nname: proofmemory\r?\ndescription: .+").MatchString(skill) {
		t.Fatal("shared skill front matter is missing")
	}
	if _, err := os.Stat(filepath.Join(root, ".codex-plugin", "mcp.json")); codex.Get("mcpServers") != jsjson.Undefined || !os.IsNotExist(err) {
		t.Fatal("Codex plugin should use manual MCP registration")
	}

	p := cliNewFixture(t)
	cwd := filepath.Join(p.repo, "working directory")
	check(t, os.Mkdir(cwd, 0700))
	name := "proofmemory"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	binary := filepath.Join(p.root, name)
	src, err := os.Open(p.cfg.goBin)
	check(t, err)
	defer src.Close()
	dst, err := os.OpenFile(binary, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0700)
	check(t, err)
	_, copyErr := io.Copy(dst, src)
	closeErr := dst.Close()
	check(t, copyErr)
	check(t, closeErr)
	p.cfg.goBin = binary
	t.Setenv("PATH", p.root+string(os.PathListSeparator)+os.Getenv("PATH"))
	invoke := func(command string, args []string, stdin string) string {
		t.Helper()
		binary, err := exec.LookPath(command)
		check(t, err)
		cfg := p.cfg
		cfg.goBin = binary
		out := cliRun(t, cfg, cwd, args, stdin, nil, nil)
		if out.code != 0 || out.stderr != "" {
			t.Fatalf("command %v exited %d: %s", args, out.code, out.stderr)
		}
		return out.stdout
	}
	start := claude.Get("hooks").(*jsjson.Object).Get("SessionStart").([]any)[0].(*jsjson.Object)
	hook := start.Get("hooks").([]any)[0].(*jsjson.Object)
	compareJSON(t, hook, jsjson.New("type", "command", "command", "proofmemory",
		"args", []any{"brief", "show", "--max-bytes", "8000"}))
	matcher, err := regexp.Compile(start.String("matcher"))
	check(t, err)
	for _, event := range []string{"startup", "resume", "clear", "compact"} {
		if !matcher.MatchString(event) {
			t.Errorf("hook misses %q", event)
		}
	}
	hookArgs := []string{"brief", "show", "--max-bytes", "8000"}
	if out := invoke(hook.String("command"), hookArgs, ""); out != "" {
		t.Fatalf("hook before setting a goal: %q", out)
	}
	invoke(p.cfg.goBin, []string{"brief", "goal", "Check the shop"}, "")
	if out := invoke(hook.String("command"), hookArgs, ""); !strings.Contains(out, "Check the shop") {
		t.Fatalf("hook did not read the caller goal: %q", out)
	}
	cmd := func(binary string) *jsjson.Object {
		return jsjson.New("command", binary, "args", []any{"mcp"})
	}
	config := parse(t, invoke(p.cfg.goBin, []string{"mcp-config"}, ""))
	compareJSON(t, config, jsjson.New("mcpServers", jsjson.New("proofmemory", cmd(p.cfg.goBin))))
	claudeServer := claude.Get("mcpServers").(*jsjson.Object).Get("proofmemory").(*jsjson.Object)
	compareJSON(t, claudeServer, cmd("proofmemory"))
	caller := invoke(p.cfg.goBin, []string{"recall", "--meko-answer", "-", "--brief", "--explain"}, `{"results":[]}`)
	if got := cliDecodeJSONObject(t, caller)["commit"]; got != p.base {
		t.Fatalf("CLI used commit %v, want %s", got, p.base)
	}
	requests := strings.Join([]string{
		`{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"2025-06-18","clientInfo":{"name":"fixture","version":"1"},"capabilities":{}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":"list","method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"recall_decisions","arguments":{"mekoAnswer":{"results":[]},"brief":true,"explain":true}}}`,
	}, "\n")
	for _, tc := range []struct{ name, binary string }{
		{"claude", claudeServer.String("command")},
		{"codex-manual", "proofmemory"},
		{"generated", config.(*jsjson.Object).Get("mcpServers").(*jsjson.Object).Get("proofmemory").(*jsjson.Object).String("command")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lines := strings.Split(strings.TrimSpace(invoke(tc.binary, []string{"mcp"}, requests)), "\n")
			if len(lines) != 3 {
				t.Fatalf("expected three MCP replies: %q", lines)
			}
			init := parse(t, lines[0]).(*jsjson.Object)
			list := parse(t, lines[1]).(*jsjson.Object)
			recall := parse(t, lines[2]).(*jsjson.Object)
			compareJSON(t, []any{init.Get("id"), list.Get("id"), recall.Get("id")}, []any{0, "list", 2})
			settings := init.Get("result").(*jsjson.Object)
			compareJSON(t, settings.Get("protocolVersion"), "2025-06-18")
			compareJSON(t, settings.Get("capabilities"), jsjson.New("tools", jsjson.New()))
			var names []any
			for _, tool := range list.Get("result").(*jsjson.Object).Get("tools").([]any) {
				names = append(names, tool.(*jsjson.Object).Get("name"))
			}
			compareJSON(t, names, []any{"submit_decision", "recall_decisions", "get_receipt", "get_brief", "update_brief", "resume"})
			if got := mcpReplyText(cliDecodeJSONObject(t, lines[2])); got != caller {
				t.Fatalf("MCP recall bytes = %q, CLI = %q", got, caller)
			}
		})
	}
}

func mcpReplyText(reply map[string]any) string {
	content := reply["result"].(map[string]any)["content"].([]any)
	return content[0].(map[string]any)["text"].(string)
}

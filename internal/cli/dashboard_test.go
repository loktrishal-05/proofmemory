package cli

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/stats"
	"github.com/loktrishal-05/proofmemory/internal/store"
)

func TestDashboardReportsRepositories(t *testing.T) {
	first := newReportRepo(t)
	second := newReportRepo(t)
	const firstSecret = "synthetic-first-dashboard-credential"
	const secondSecret = "synthetic-second-dashboard-credential"
	for repo, secret := range map[string]string{first: firstSecret, second: secondSecret} {
		if err := os.WriteFile(filepath.Join(repo, ".env"), []byte("FIXTURE_DASHBOARD_TOKEN="+secret), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for repo, entry := range map[string]*jsjson.Object{
		first:  jsjson.New("type", "receipt", "id", "PM-first", "verdict", "rejected", "claim", "<script>alert(1)</script> "+firstSecret),
		second: jsjson.New("type", "receipt", "id", "PM-second", "verdict", "inconclusive", "claim", "Second & final "+secondSecret+" "+firstSecret),
	} {
		if _, err := store.Record(repo, entry, nil); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv(stats.EnvVar, "1")
	if err := stats.Record(first, stats.EventFor("fixture", []byte("example"), 13)); err != nil {
		t.Fatal(err)
	}
	t.Setenv(stats.EnvVar, "")
	cwd := filepath.Dir(first)
	var stderr bytes.Buffer
	args := []string{"dashboard", "--out", "report.html", "--repo", filepath.Base(first), "--repo", second}
	if code := RunInDir(cwd, args, nil, io.Discard, &stderr); code != 0 {
		t.Fatalf("dashboard exit %d: %s", code, stderr.String())
	}
	data, err := os.ReadFile(filepath.Join(cwd, "report.html"))
	if err != nil {
		t.Fatal(err)
	}
	page := string(data)
	sections := strings.Split(page, "<section>")
	if len(sections) != 3 || strings.Contains(page, "<script") || strings.Contains(page, firstSecret) || strings.Contains(page, secondSecret) {
		t.Fatalf("unexpected dashboard: %s", page)
	}
	for i, want := range [][]string{
		{"<li>rejected (1)</li>", "PM-first", "&lt;script&gt;alert(1)&lt;/script&gt; [REDACTED]", "<caption>Usage stats</caption>", "<td>fixture</td><td>1</td><td>7</td><td>13</td>"},
		{"<li>inconclusive (1)</li>", "PM-second", "Second &amp; final [REDACTED] [REDACTED]"},
	} {
		for _, fragment := range want {
			if !strings.Contains(sections[i+1], fragment) {
				t.Errorf("repository %d missing %q", i+1, fragment)
			}
		}
	}
	if strings.Contains(sections[2], "Usage stats") {
		t.Error("usage stats appeared for the repository with no events")
	}
}

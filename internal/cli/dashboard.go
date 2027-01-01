package cli

import (
	"html/template"
	"strings"

	"github.com/loktrishal-05/proofmemory/internal/ledger"
	"github.com/loktrishal-05/proofmemory/internal/stats"
	"github.com/loktrishal-05/proofmemory/internal/store"
)

type dashboardRepo struct {
	Path     string
	Counts   map[string]int
	Receipts []*store.State
	Stats    stats.Summary
}

var dashboardPage = template.Must(template.New("dashboard").Funcs(template.FuncMap{
	"scrub": func(text string) (string, error) { return ledger.Scrub(text, nil) },
}).Parse(`<!doctype html>
<html lang="en">
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>ProofMemory dashboard</title>
<style>
body { font: 1rem system-ui, sans-serif; margin: 2rem; overflow-wrap: anywhere; }
table { border-collapse: collapse; text-align: left; }
th, td { border: 1px solid #888; padding: .35rem .6rem; vertical-align: top; }
</style>
<main>
<h1>ProofMemory dashboard</h1>
{{range .}}<section>
<h2>{{scrub .Path}}</h2>
{{if .Counts}}<ul aria-label="Receipt counts by status">
{{range $status, $count := .Counts}}<li>{{$status}} ({{$count}})</li>
{{end}}</ul>{{end}}
<table>
<caption>Receipts</caption>
<thead><tr><th scope="col">ID</th><th scope="col">Status</th><th scope="col">Rule</th><th scope="col">Claim</th></tr></thead>
<tbody>
{{range .Receipts}}<tr><td>{{scrub (.Receipt.String "id")}}</td><td>{{.Status}}</td><td>{{scrub (.Receipt.String "ruleKey")}}</td><td>{{scrub (.Receipt.String "claim")}}</td></tr>
{{else}}<tr><td colspan="4">No receipts</td></tr>
{{end}}</tbody>
</table>
{{with .Stats.Commands}}<table>
<caption>Usage stats</caption>
<thead><tr><th scope="col">Command</th><th scope="col">Calls</th><th scope="col">Bytes</th><th scope="col">Milliseconds</th><th scope="col">Repeated calls</th><th scope="col">Repeated bytes</th></tr></thead>
<tbody>
{{range $command, $total := .}}<tr><td>{{scrub $command}}</td><td>{{$total.Calls}}</td><td>{{$total.Bytes}}</td><td>{{$total.Millis}}</td><td>{{$total.Repeated}}</td><td>{{$total.RepeatedBytes}}</td></tr>
{{end}}</tbody>
</table>{{end}}
</section>
{{end}}</main>
</html>
`))

func writeDashboard(repos []string, path string) error {
	reports := make([]dashboardRepo, 0, len(repos))
	for _, repo := range repos {
		receipts, err := store.ReceiptsOrdered(repo)
		if err != nil {
			return err
		}
		summary, err := stats.Show(repo)
		if err != nil {
			return err
		}
		counts := make(map[string]int)
		for _, state := range receipts {
			counts[state.Status]++
		}
		reports = append(reports, dashboardRepo{Path: repo, Counts: counts, Receipts: receipts, Stats: summary})
	}
	var page strings.Builder
	if err := dashboardPage.Execute(&page, reports); err != nil {
		return err
	}
	return writeNewReport(path, page.String())
}

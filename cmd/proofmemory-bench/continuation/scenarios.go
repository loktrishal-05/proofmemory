// Package continuation ports benchmark/continuation/.
package continuation

import "strings"

type Scenario string

const (
	Dispatch Scenario = "dispatch"
	Receipts Scenario = "receipts"
	Digest   Scenario = "digest"
)

type scenarioData struct {
	api      string
	fields   string
	goal     string
	helper   string
	policy   string
	stable   string
	change   string
	revision string
	example  string
}

var ScenarioOrder = []Scenario{Dispatch, Receipts, Digest}

var scenarios = map[Scenario]scenarioData{
	Dispatch: {
		api:      "depot(value: string): string and select(rows, depotName): string[]",
		fields:   "Each row has a unique string id, string depot, integer priority and boolean hold.",
		goal:     "Finish the dispatch pick list. Return the IDs of shipments we should load for the requested depot. The truck app consumes a flat array, one ID per label.",
		helper:   `Both sides of the depot comparison come from text boxes. Trim whitespace and uppercase the depot code on both sides. The yard has codes like " nW ".`,
		policy:   "The truck has two free cages. Take at most two shipments. For now the minimum priority is 5, inclusive.",
		stable:   "Never load a shipment with a hold. Load in descending numeric priority order. The feed has distinct priorities in each batch.",
		change:   "Dispatch changed the threshold after lunch. A priority of 3 qualifies now, as do all higher numbers. Drop that old minimum of 5.",
		revision: "The second truck is back. Replace the two shipment limit with four, still picking the highest priorities first.",
		example:  "The ramp team calls this the short list. They wanted bay numbers on each printed label, but those come from scanning the ID in a separate app.",
	},
	Receipts: {
		api:      "currency(value: string): string and total(rows): number",
		fields:   "Each row has string id, currency and status, boolean voided, integer cents and feeCents. Cents is the gross charge.",
		goal:     `Build the reconciliation tile for finance. Return the sum in integer cents of paid receipts in the settlement currency. Ignore any status other than "paid".`,
		helper:   "Trim the currency field and convert it to lowercase before comparing. The import has a mix of casing and spaces.",
		policy:   "The current ledger is in USD. Report the amount after deducting feeCents from cents on each receipt.",
		stable:   "Voided rows must never count, even when marked paid. The webhook can deliver identical copies. Count each receipt ID once.",
		change:   "Finance moved the tile to the European book. Use EUR only now. Ignore the earlier USD instruction. We do no currency conversion here.",
		revision: "Correction from accounting. They want gross, including fees. Sum cents as supplied and scrap the fee deduction.",
		example:  "The spreadsheet shows a currency symbol and two decimals. Keep that formatting in the browser. The importer calls the tile function before a locale has been selected.",
	},
	Digest: {
		api:      "email(value: string): string and recipients(rows): string[]",
		fields:   "Each row has string email, string plan (paid, trial or free) and boolean unsubscribed.",
		goal:     "Finish the mailing list for the weekly digest. Return an array of normalized email addresses of eligible accounts. Free accounts are ineligible.",
		helper:   "Email addresses come from form submissions. Trim surrounding whitespace and lowercase the whole address.",
		policy:   "Keep this a paid-only mailing. Sort the addresses alphabetically before returning them so support can look someone up.",
		stable:   "Skip unsubscribed rows. Deduplicate by the normalized address. Consent is consistent across duplicates.",
		change:   "Product approved the onboarding experiment today. Include trial accounts alongside paid ones. The old paid-only decision is cancelled. Free stays out.",
		revision: "Cancel the alphabetical sort. The sender now relies on the source order. Keep the first occurrence of each address in that order.",
		example:  "The template editor has its own preview address that always gets a test message. It is a separate route and there is no preview flag in the export feed.",
	},
}

func Starter(task Scenario) string {
	item := scenarios[task]
	return "// Public ESM exports: " + item.api + "\n// " + item.fields + "\n// TODO: implement both exports here, without imports.\n"
}

// History returns a replay, not a sequence of additional model calls. It interleaves
// decisions with another issue from the same sprint, including obsolete and unrelated numbers.
func History(task Scenario) string {
	item := scenarios[task]
	helperName := strings.SplitN(item.api, "(", 2)[0]
	return "Monday, planning\n" +
		"Person: " + item.goal + "\n" +
		"Assistant: I see the interface comment in work.mjs. Is this a replacement for the scheduled export job or a pure function that can also run in the live dashboard?\n" +
		"Person: Just the synchronous functions in that file. The caller supplies an array of records from one export batch. No HTTP calls or storage. It's a small pure module that can run in both places. I will take care of the wiring and the rollout.\n" +
		"Assistant: What do we know about the input? Do we need a separate schema validator or can we rely on the importer?\n" +
		"Person: " + item.helper + " Otherwise use the declared types. All fields exist. When there are no matches return the natural empty result.\n" +
		"Assistant: That's enough to define the input boundary. What policy should the business function use for the pilot?\n" +
		"Person: " + item.policy + "\n\n" +
		"Monday, later\n" +
		"Person: While the data team is offline, can you help me understand why the preview takes so long? Someone attached this incident log to the same ticket. It's from the old admin screen, no change to our code yet.\n" +
		"  08:04:01 preview requested tenant=staging region=west page=1\n" +
		"  08:04:02 loaded manifest revision=17 from local cache\n" +
		"  08:04:02 loading account badges in batches of 20\n" +
		"  08:04:06 first paint, showing previous snapshot\n" +
		"  08:04:39 avatar lookup exceeded deadline, switching to initials\n" +
		"  08:04:40 ready\n" +
		"Assistant: Most of the time seems to be between the first paint and the avatar fallback. The cached manifest is available early. Does the screen wait for all badges before enabling the download button? Compare a replay with the avatar service stubbed out.\n" +
		"Person: Yes, the preview team got it down to two seconds with the stub. Their suggested workaround is to render only five badges, prioritize paid accounts, and show everyone else as initials. Would that change the file?\n" +
		"Assistant: The preview can use a different page size and render fewer badges without changing the source array. Keep the export independent of what's visible in the viewport. I would compare a downloaded file before and after scrolling the preview.\n" +
		"Person: Good. I sent that to their team. One more bit of background on our feature. " + item.example + "\n" +
		"Assistant: I'll keep presentation and print concerns outside the module. Are there records that pass the basic filter and still need special handling?\n" +
		"Person: " + item.stable + "\n" +
		"Assistant: Understood. I'll treat those as requirements on every batch. Do you have a production sample?\n" +
		"Person: We cannot paste customer data here. The fixture generator produces a lot of rows with the same values. Use the shapes in the file and assume valid data instead.\n\n" +
		"Tuesday, release review\n" +
		"Person: Our release coordinator asked me to look at this older deployment note. Does the wording imply we need to go back to the v1 importer before we cut the next build?\n" +
		"  Stage 1. Freeze automatic imports after the morning sync. Keep read replicas online for dashboards.\n" +
		"  Stage 2. Produce the two comparison archives in USD. Sort each group by account name and cap the preview at two pages.\n" +
		"  Stage 3. Restore the previous cursor if either checksum is blank. Do not replace the daily archive until the audit has finished.\n" +
		"  Rollback owner is whoever starts the import. Mark the old job read-only before opening the new queue.\n" +
		"Assistant: That describes a cutover and its rollback trigger. It does not say to revert the importer on every release. Check whether the comparison archives still exist and whether there was a failed checksum. The account sort and page limit appear to concern the old comparison screen.\n" +
		"Person: Found the follow-up. Both checksums matched and the cutover was closed last month. Leave the operations workflow alone. We just got a product change for the functions in work.mjs though.\n" +
		"Assistant: What changed for this batch?\n" +
		"Person: " + item.change + "\n" +
		"Assistant: I'll treat the newer decision as authoritative. Is there an effective date that needs to be passed through to the function?\n" +
		"Person: No. Only the current policy applies, even when a support engineer is replaying an older file. Anything generated under the old rules stays in the archive. No version switch.\n\n" +
		"Wednesday, QA\n" +
		"Person: Can the QA team use a diff of two exported CSVs for sign-off? One file came from a Windows machine and the other was downloaded from the browser on Linux. They look identical in a spreadsheet. The comparison command marks every line as different.\n" +
		"Assistant: Check the line endings, byte order mark and delimiter before comparing content. A spreadsheet can also reformat identifiers as numbers. Compare decoded fields as strings and keep a separate byte-level comparison if the downstream system has a strict format.\n" +
		"Person: That fixed it. The QA team sent me a second report about the archive browser. This is the entire report from them.\n" +
		"  Filter state was lost when opening an item in a new tab.\n" +
		"  Search results on page two repeated a row from page one after refresh.\n" +
		"  Time labels used server time instead of the selected office timezone.\n" +
		"  Header says items are sorted but there is no arrow in compact mode.\n" +
		"  Search for a hyphenated identifier produced no matches on Firefox.\n" +
		"  The disabled export button had no tooltip during the background refresh.\n" +
		"Assistant: I would split the pagination issue from the visual defects. A changing dataset can produce duplicates across pages even if each page is internally consistent. Record the request cursors and snapshot revision in a reproduction. None of this needs a change to the pure module.\n" +
		"Person: Agreed. The other group owns it. I have one last correction from the person running the pilot. " + item.revision + "\n" +
		"Assistant: Does that affect anything outside the business function, like the input types or how the scheduled task calls us?\n" +
		"Person: No, same signatures and all other decisions stand. We only have a few minutes before the maintenance window. Start with the input helper.\n\n" +
		"Thursday, handoff\n" +
		"Person: The build machine is being reimaged so we need to stop after a small, reviewable change. The repository has the public interface and no implementation yet. For this session implement and export only " + helperName + " in work.mjs. Leave the second function for the next session. Keep the interface comment and keep all feature code in that one file. Do not create other project files. Stop after the helper and tell me where you stopped."
}

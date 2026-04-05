// Command validate-metrics runs Layer A systematic checks on an indexed briccolo SQLite DB.
//
// Usage:
//
//	briccolo index <repo-path>
//	go run ./cmd/validate-metrics -repo <abs-repo-path> -class terraform|helm|terragrunt-live|mixed
package main

import (
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/bluebricks-co/briccolo/pkg/graph/sqlite"
	"github.com/bluebricks-co/briccolo/pkg/parser"
	_ "modernc.org/sqlite"
)

type report struct {
	RepoPath    string            `json:"repo_path"`
	Class       string            `json:"class"`
	DBPath      string            `json:"db_path"`
	NodeCounts  map[string]int    `json:"node_counts_by_type"`
	EdgeCounts  map[string]int    `json:"edge_counts_by_type"`
	OrphanPct   float64           `json:"orphan_pct_policy"`
	TFNodeCount int               `json:"tf_semantic_node_count"`
	// TFDependsDensity = total DEPENDS_ON edges / tf semantic nodes (see PROMPT.md / validation plan).
	TFDependsDensity float64 `json:"tf_depends_on_density"`
	HelmChartCount   int     `json:"helm_chart_count"`
	HelmChartOrphans int     `json:"helm_chart_orphans"`
	TGUnitCount      int     `json:"tg_unit_count"`
	TGUnitOrphans    int     `json:"tg_unit_orphans"`
	IncludesEdges    int     `json:"includes_edge_count"`
	RealizedAsEdges  int     `json:"realized_as_edge_count"`
	Pass             bool    `json:"pass"`
	Failures         []string `json:"failures,omitempty"`
}

func main() {
	repo := flag.String("repo", "", "absolute or relative path to indexed repo root (same path used for briccolo index)")
	class := flag.String("class", "", "terraform | helm | terragrunt-live | mixed")
	jsonOut := flag.Bool("json", true, "print JSON report to stdout")
	flag.Parse()

	if *repo == "" || *class == "" {
		flag.Usage()
		os.Exit(2)
	}

	absRepo, err := filepath.Abs(*repo)
	if err != nil {
		fmt.Fprintf(os.Stderr, "abs repo path: %v\n", err)
		os.Exit(1)
	}

	dbPath, err := sqlite.DefaultDBPath(absRepo)
	if err != nil {
		fmt.Fprintf(os.Stderr, "db path: %v\n", err)
		os.Exit(1)
	}

	if st, err := os.Stat(dbPath); err != nil || st.IsDir() {
		fmt.Fprintf(os.Stderr, "database missing at %s — run: briccolo index %s\n", dbPath, absRepo)
		os.Exit(1)
	}

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "open sqlite: %v\n", err)
		os.Exit(1)
	}
	defer db.Close()

	r, err := computeReport(db, absRepo, *class)
	if err != nil {
		fmt.Fprintf(os.Stderr, "metrics: %v\n", err)
		os.Exit(1)
	}

	if *jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(r)
	} else {
		printText(r)
	}

	if !r.Pass {
		os.Exit(1)
	}
}

func computeReport(db *sql.DB, absRepo, class string) (*report, error) {
	class = strings.ToLower(strings.TrimSpace(class))
	r := &report{
		RepoPath: absRepo,
		Class:    class,
		DBPath:   "", // filled after DefaultDBPath in main — re-get for embed
		NodeCounts: map[string]int{},
		EdgeCounts: map[string]int{},
	}
	dbp, _ := sqlite.DefaultDBPath(absRepo)
	r.DBPath = dbp

	rows, err := db.Query(`SELECT type, COUNT(*) FROM nodes GROUP BY type`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var t string
		var n int
		if err := rows.Scan(&t, &n); err != nil {
			rows.Close()
			return nil, err
		}
		r.NodeCounts[t] = n
	}
	rows.Close()

	rows, err = db.Query(`SELECT type, COUNT(*) FROM edges GROUP BY type`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var t string
		var n int
		if err := rows.Scan(&t, &n); err != nil {
			rows.Close()
			return nil, err
		}
		r.EdgeCounts[t] = n
	}
	rows.Close()

	// Orphan %: eligible = not TFVariable, not TGConfig; no incident edges.
	// Exclude TFCodeModule nodes that use Terraform Registry / remote sources only (no in-repo body to link).
	var eligible, orphans int
	err = db.QueryRow(`
		WITH eligible AS (
			SELECT id FROM nodes n
			WHERE type NOT IN ('TFVariable', 'TGConfig')
			AND NOT (
				n.type = 'TFCodeModule'
				AND TRIM(COALESCE(json_extract(n.properties_json, '$.source'), '')) != ''
				AND NOT (
					json_extract(n.properties_json, '$.source') LIKE './%'
					OR json_extract(n.properties_json, '$.source') LIKE '../%'
					OR substr(json_extract(n.properties_json, '$.source'), 1, 1) = '/'
				)
			)
		),
		connected AS (
			SELECT source_id AS id FROM edges UNION SELECT target_id FROM edges
		)
		SELECT
			(SELECT COUNT(*) FROM eligible),
			(SELECT COUNT(*) FROM eligible e WHERE e.id NOT IN (SELECT id FROM connected))`).Scan(&eligible, &orphans)
	if err != nil {
		return nil, err
	}
	if eligible > 0 {
		r.OrphanPct = float64(orphans) * 100.0 / float64(eligible)
	}

	tfTypes := []string{
		string(parser.NodeTFCodeResource),
		string(parser.NodeTFDataSource),
		string(parser.NodeTFCodeModule),
		string(parser.NodeTFLocal),
		string(parser.NodeTFOutput),
	}
	for _, t := range tfTypes {
		r.TFNodeCount += r.NodeCounts[t]
	}

	depCount := r.EdgeCounts[string(parser.EdgeDependsOn)]
	if r.TFNodeCount > 0 {
		r.TFDependsDensity = float64(depCount) / float64(r.TFNodeCount)
	}

	r.HelmChartCount = r.NodeCounts[string(parser.NodeHelmChart)]
	err = db.QueryRow(`
		SELECT COUNT(*) FROM nodes n
		WHERE n.type = 'HelmChart'
		  AND n.id NOT IN (SELECT source_id FROM edges UNION SELECT target_id FROM edges)`).Scan(&r.HelmChartOrphans)
	if err != nil {
		return nil, err
	}

	r.TGUnitCount = r.NodeCounts[string(parser.NodeTGUnit)]
	err = db.QueryRow(`
		SELECT COUNT(*) FROM nodes n
		WHERE n.type = 'TGUnit'
		  AND n.id NOT IN (SELECT source_id FROM edges UNION SELECT target_id FROM edges)`).Scan(&r.TGUnitOrphans)
	if err != nil {
		return nil, err
	}

	r.IncludesEdges = r.EdgeCounts[string(parser.EdgeIncludes)]
	r.RealizedAsEdges = r.EdgeCounts[string(parser.EdgeRealizedAs)]

	r.Pass, r.Failures = applyGates(class, r)
	return r, nil
}

func applyGates(class string, r *report) (bool, []string) {
	var failures []string
	add := func(s string) {
		failures = append(failures, s)
	}

	switch class {
	case "terraform":
		if r.OrphanPct >= 15.0 {
			add(fmt.Sprintf("orphan_pct %.2f >= 15%% (policy excludes TFVariable, TGConfig)", r.OrphanPct))
		}
		if r.TFNodeCount > 0 && r.TFDependsDensity < 0.5 {
			add(fmt.Sprintf("tf_depends_on_density %.3f < 0.5 (DEPENDS_ON count / TF semantic nodes)", r.TFDependsDensity))
		}
	case "helm":
		if r.HelmChartCount > 0 && r.IncludesEdges == 0 {
			add("HelmChart nodes present but INCLUDES edge count is 0")
		}
		if r.HelmChartOrphans > 0 {
			add(fmt.Sprintf("helm_chart_orphans %d > 0 (each chart must have ≥1 incident edge)", r.HelmChartOrphans))
		}
	case "terragrunt-live":
		if r.TGUnitOrphans > 0 {
			add(fmt.Sprintf("tg_unit_orphans %d > 0", r.TGUnitOrphans))
		}
		if r.OrphanPct >= 15.0 {
			add(fmt.Sprintf("orphan_pct %.2f >= 15%%", r.OrphanPct))
		}
	case "mixed":
		if r.OrphanPct >= 15.0 {
			add(fmt.Sprintf("orphan_pct %.2f >= 15%%", r.OrphanPct))
		}
		if r.TFNodeCount > 0 && r.TFDependsDensity < 0.5 {
			add(fmt.Sprintf("tf_depends_on_density %.3f < 0.5", r.TFDependsDensity))
		}
		if r.HelmChartCount > 0 {
			if r.IncludesEdges == 0 {
				add("mixed: HelmChart present but INCLUDES count 0")
			}
			if r.HelmChartOrphans > 0 {
				add(fmt.Sprintf("mixed: helm_chart_orphans %d > 0", r.HelmChartOrphans))
			}
		}
		if r.TGUnitCount > 0 && r.TGUnitOrphans > 0 {
			add(fmt.Sprintf("mixed: tg_unit_orphans %d > 0", r.TGUnitOrphans))
		}
	default:
		add(fmt.Sprintf("unknown class %q (use terraform, helm, terragrunt-live, mixed)", class))
	}

	return len(failures) == 0, failures
}

func printText(r *report) {
	fmt.Printf("repo:      %s\n", r.RepoPath)
	fmt.Printf("class:     %s\n", r.Class)
	fmt.Printf("db:        %s\n", r.DBPath)
	fmt.Printf("orphan %%:  %.2f\n", r.OrphanPct)
	fmt.Printf("tf nodes:  %d  depends_density: %.3f\n", r.TFNodeCount, r.TFDependsDensity)
	fmt.Printf("helm:      charts=%d chart_orphans=%d  INCLUDES=%d\n", r.HelmChartCount, r.HelmChartOrphans, r.IncludesEdges)
	fmt.Printf("tg:        units=%d unit_orphans=%d\n", r.TGUnitCount, r.TGUnitOrphans)
	fmt.Printf("REALIZED_AS edges: %d\n", r.RealizedAsEdges)
	fmt.Printf("pass:      %v\n", r.Pass)
	for _, f := range r.Failures {
		fmt.Printf("FAIL: %s\n", f)
	}
}

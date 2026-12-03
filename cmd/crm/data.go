package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/criptogus/agentic-crm/internal/crm"
)

// ownerData runs owner-only adoption commands: import, shadow comparison and IDs.
func ownerData(cmd string, args []string) error {
	f := flag.NewFlagSet(cmd, flag.ContinueOnError)
	dir := f.String("workspace", "data", "CRM workspace")
	markdown := f.String("markdown", "", "import-suggest: folder of Markdown notes with frontmatter")
	csvPath := f.String("csv", "", "import-suggest: CSV export with a header row")
	idColumn := f.String("id-column", "", "import-suggest: CSV column with a stable record ID")
	plan := f.String("plan", "", "import / shadow-report: plan JSON from import-suggest (edited)")
	apply := f.Bool("apply", false, "import / assign-ids: write changes (default is a dry run)")
	allowExternal := f.Bool("allow-external", false, "assign-ids: also write IDs into a read-only external brain")
	if e := f.Parse(args); e != nil {
		return e
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if cmd == "import-suggest" {
		src := crm.ImportSource{Kind: "markdown", Path: *markdown, IDColumn: *idColumn}
		if *csvPath != "" {
			src = crm.ImportSource{Kind: "csv", Path: *csvPath, IDColumn: *idColumn}
		}
		if src.Path == "" {
			return fmt.Errorf("give --markdown DIR or --csv FILE")
		}
		abs, e := filepath.Abs(src.Path)
		if e != nil {
			return e
		}
		src.Path = abs
		p, e := crm.SuggestImport(src)
		if e != nil {
			return e
		}
		return enc.Encode(p)
	}
	c, e := crm.LoadConfig(filepath.Join(*dir, "config.json"))
	if e != nil {
		return e
	}
	if cmd == "assign-ids" {
		r, e := crm.AssignIDs(c, *apply, *allowExternal)
		if e != nil {
			return e
		}
		return enc.Encode(r)
	}
	if *plan == "" {
		return fmt.Errorf("--plan FILE required")
	}
	raw, e := os.ReadFile(*plan)
	if e != nil {
		return e
	}
	var p crm.ImportPlan
	if e = json.Unmarshal(raw, &p); e != nil {
		return e
	}
	s, e := crm.Open(filepath.Join(*dir, "crm.db"))
	if e != nil {
		return e
	}
	defer s.DB.Close()
	if cmd == "shadow-report" {
		r, e := crm.Shadow(s, c, p)
		if e != nil {
			return e
		}
		return enc.Encode(r)
	}
	r, e := crm.Import(s, c, p, *apply)
	if e != nil {
		return e
	}
	if e := enc.Encode(r); e != nil {
		return e
	}
	if r.Failed > 0 {
		return fmt.Errorf("import contains %d failed records; review the report before retrying", r.Failed)
	}
	return nil
}

func fileExists(p string) bool { _, e := os.Stat(p); return e == nil }

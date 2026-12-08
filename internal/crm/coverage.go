package crm

import (
	"fmt"
	"sort"
	"strings"
)

// CoverageReport tells an agent, and through it the human, how much of the
// previous system the CRM actually sees. A new CRM that silently reads only
// part of the old data is worse than one that says so.
type CoverageReport struct {
	Mode                  string           `json:"mode"`
	ReadsInPlace          bool             `json:"reads_in_place" jsonschema:"true: the CRM reads your notes where they are and copies nothing"`
	Folders               []FolderCoverage `json:"folders"`
	Notes                 int              `json:"markdown_notes"`
	Loaded                int              `json:"loaded"`
	LoadedConfidential    int              `json:"loaded_confidential"`
	NotLoaded             int              `json:"not_loaded"`
	VisibleToCaller       *int             `json:"visible_to_you,omitempty"`
	Opportunities         int              `json:"opportunities"`
	ImportedOpportunities int              `json:"imported_opportunities" jsonschema:"Opportunities that came from crm import (have external_ref)"`
	AgentsReadingConf     []string         `json:"agents_with_confidential_access,omitempty"`
	VerificationScope     string           `json:"verification_scope"`
	MigrationVerification string           `json:"migration_verification"`
	Complete              bool             `json:"complete"`
	Warnings              []string         `json:"warnings"`
	TellTheHuman          string           `json:"tell_the_human" jsonschema:"Say this to the owner in their language after install and whenever it changes"`
}

// BuildCoverage summarizes a scan. visible is what the calling agent can read
// (nil when unknown); readConfidential reports whether the caller may read
// confidential notes; agentsWithConf lists agents that can (nil when unknown).
func BuildCoverage(c Config, scan Scan, s *Store, visible *int, readConfidential bool, agentsWithConf []string) CoverageReport {
	r := CoverageReport{VerificationScope: "mapped_folders_only", MigrationVerification: "unknown", Mode: c.Mode, ReadsInPlace: c.Mode != "native", Folders: scan.Coverage, Warnings: []string{}, VisibleToCaller: visible, AgentsReadingConf: agentsWithConf}
	folders := []string{}
	for _, f := range scan.Coverage {
		r.Notes += f.Notes
		r.Loaded += f.Loaded
		r.LoadedConfidential += f.Confidential
		folders = append(folders, f.Folder)
		w := func(n int, msg string) {
			if n > 0 {
				r.Warnings = append(r.Warnings, fmt.Sprintf("%s: %d %s", f.Folder, n, msg))
			}
		}
		if f.Missing {
			r.Warnings = append(r.Warnings, f.Folder+": folder not found — check the mapping in config.json")
		}
		w(f.OtherType, "notes have a different type and were ignored; if some are "+plural(f.Kind)+", set type: "+typeHint(f.Kind))
		w(f.NoFrontmatter, "notes have no frontmatter and were ignored; add a --- block with type and title")
		w(f.NoName, "notes have no title or name and were ignored")
		w(f.Duplicates, "notes share an ID and were all excluded; run crm assign-ids")
		w(f.Unreadable, "notes could not be read (larger than 1 MiB or malformed frontmatter)")
		w(f.Blocked, "notes are marked restricted/secret and are never shown to agents (by design)")
		w(f.HiddenStatus, "notes have a hidden status and are never shown to agents")
	}
	r.NotLoaded = r.Notes - r.Loaded
	if r.LoadedConfidential > 0 {
		if agentsWithConf != nil && len(agentsWithConf) == 0 {
			r.Warnings = append(r.Warnings, fmt.Sprintf("%d of %d loaded notes are confidential and NO agent can read them. Ask the owner whether agents may read confidential notes; if yes, add \"brain:read_confidential\": \"allow\" to those agents in policy.json", r.LoadedConfidential, r.Loaded))
		} else if !readConfidential && visible != nil {
			r.Warnings = append(r.Warnings, fmt.Sprintf("%d of %d loaded notes are confidential and hidden from you (missing scope brain:read_confidential)", r.LoadedConfidential, r.Loaded))
		}
	}
	if s != nil {
		if deals, e := s.Deals(); e == nil {
			r.Opportunities = len(deals)
			for _, d := range deals {
				if d.ExternalRef != "" {
					r.ImportedOpportunities++
				}
			}
		} else {
			r.Warnings = append(r.Warnings, "Opportunity coverage unavailable; inspect the owner database before relying on this report")
		}
	} else {
		r.Warnings = append(r.Warnings, "Opportunity coverage not checked; no database was available")
	}
	if r.ReadsInPlace && r.ImportedOpportunities == 0 {
		r.Warnings = append(r.Warnings, "No opportunities were imported. Deals, pipeline stages and history from a previous CRM are NEVER copied automatically: run crm import-suggest, crm import --apply and crm shadow-report (docs/ADOPTION.md)")
	}
	if r.ReadsInPlace {
		r.Warnings = append(r.Warnings, "Only these folders are read: "+strings.Join(folders, ", ")+". Data in other folders, other repositories, spreadsheets or apps is not seen until it is mapped or imported")
	}
	// Most consequential gaps first: confidentiality and missing opportunities.
	sort.SliceStable(r.Warnings, func(i, j int) bool { return rank(r.Warnings[i]) < rank(r.Warnings[j]) })
	r.Complete = len(r.Warnings) == 0
	vis := ""
	if visible != nil {
		vis = fmt.Sprintf(" This agent can read %d of them.", *visible)
	}
	r.TellTheHuman = fmt.Sprintf("The new CRM loaded %d of %d notes from your data (%d not loaded; %d confidential).%s It has %d opportunities, %d imported from your previous system.", r.Loaded, r.Notes, r.NotLoaded, r.LoadedConfidential, vis, r.Opportunities, r.ImportedOpportunities)
	if !r.Complete {
		r.TellTheHuman += " It does NOT yet have everything from your previous CRM: " + r.Warnings[0] + ". Compare the owner source inventory and accept intentional exclusions before relying on it."
	}
	return r
}

func typeHint(kind string) string {
	if kind == "organization" {
		return "company"
	}
	return kind
}

func plural(kind string) string {
	switch kind {
	case "person":
		return "people"
	case "organization":
		return "companies"
	}
	return kind + "s"
}

func rank(w string) int {
	switch {
	case strings.Contains(w, "confidential"):
		return 0
	case strings.HasPrefix(w, "No opportunities"):
		return 1
	case strings.HasPrefix(w, "Only these folders"):
		return 3
	}
	return 2
}

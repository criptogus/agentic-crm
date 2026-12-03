package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/criptogus/agentic-crm/internal/crm"
)

// ownerSubject runs data subject requests as the OS owner, outside agent tokens.
func ownerSubject(cmd string, args []string) error {
	f := flag.NewFlagSet(cmd, flag.ContinueOnError)
	dir := f.String("workspace", "data", "CRM workspace")
	entity := f.String("entity", "", "entity ID of the person")
	email := f.String("email", "", "email address of the person")
	phone := f.String("phone", "", "phone number of the person")
	out := f.String("out", "", "subject-export: write the JSON report to this new file (mode 0600)")
	confirm := f.Bool("confirm", false, "subject-erase: required; erasure cannot be undone")
	if e := f.Parse(args); e != nil {
		return e
	}
	c, e := crm.LoadConfig(filepath.Join(*dir, "config.json"))
	if e != nil {
		return e
	}
	s, e := crm.Open(filepath.Join(*dir, "crm.db"))
	if e != nil {
		return e
	}
	defer s.DB.Close()
	q := crm.SubjectSelector{EntityID: *entity, Email: *email, Phone: *phone}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if cmd == "subject-export" {
		r, e := crm.SubjectExport(s, c, q)
		if e != nil {
			return e
		}
		if *out == "" {
			return enc.Encode(r)
		}
		file, e := os.OpenFile(*out, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			return e
		}
		w := json.NewEncoder(file)
		w.SetIndent("", "  ")
		if e = w.Encode(r); e != nil {
			file.Close()
			return e
		}
		if e = file.Close(); e != nil {
			return e
		}
		return enc.Encode(map[string]any{"written": *out, "entities": len(r.Entities), "opportunities": len(r.Opportunities), "sources": len(r.Sources), "actions": len(r.Actions)})
	}
	if !*confirm {
		return fmt.Errorf("subject-erase cannot be undone: review subject-export first, then repeat with --confirm")
	}
	r, e := crm.SubjectErase(s, c, q)
	if e != nil {
		_ = enc.Encode(map[string]any{"partial_result": r, "error": e.Error()})
		return e
	}
	return enc.Encode(r)
}

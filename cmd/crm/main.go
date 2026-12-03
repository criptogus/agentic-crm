package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"github.com/criptogus/agentic-crm/internal/crm"
	"github.com/criptogus/agentic-crm/internal/web"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

func main() {
	if e := run(); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
func run() error {
	if len(os.Args) < 2 {
		return fmt.Errorf("usage: crm init|serve|doctor|search|export --workspace DIR [--config FILE] [--query TEXT] [--port 7331]")
	}
	cmd := os.Args[1]
	f := flag.NewFlagSet(cmd, flag.ContinueOnError)
	dir := f.String("workspace", "data", "private CRM workspace")
	cfg := f.String("config", "", "brain config; defaults to workspace/config.json")
	query := f.String("query", "", "search text")
	port := f.Int("port", 7331, "loopback port")
	if e := f.Parse(os.Args[2:]); e != nil {
		return e
	}
	if cmd == "init" {
		return crm.Init(*dir)
	}
	if *cfg == "" {
		*cfg = filepath.Join(*dir, "config.json")
	}
	c, e := crm.LoadConfig(*cfg)
	if e != nil {
		return e
	}
	encode := func(v any) error { enc := json.NewEncoder(os.Stdout); enc.SetIndent("", "  "); return enc.Encode(v) }
	if cmd == "doctor" || cmd == "search" {
		v, e := crm.ScanBrain(c)
		if e != nil {
			return e
		}
		if cmd == "doctor" {
			e = encode(map[string]any{"mode": c.Mode, "read_only": v.ReadOnly, "entities": len(v.Entities), "issues": v.Issues, "external_writes": false, "outbound_sending": false})
			if e != nil {
				return e
			}
			if len(v.Entities) == 0 {
				return fmt.Errorf("no entities found: create native entities or review mapping")
			}
			return nil
		}
		filtered := []crm.Entity{}
		for _, x := range v.Entities {
			if *query == "" || contains(x.Name+" "+x.Content, *query) {
				filtered = append(filtered, x)
			}
		}
		return encode(filtered)
	}
	s, e := crm.Open(filepath.Join(*dir, "crm.db"))
	if e != nil {
		return e
	}
	defer s.DB.Close()
	switch cmd {
	case "export":
		v, e := s.Export()
		if e != nil {
			return e
		}
		return encode(v)
	case "serve":
		addr := fmt.Sprintf("127.0.0.1:%d", *port)
		log.Printf("Agentic CRM alpha: http://%s (local owner only; no outbound sending)", addr)
		srv := http.Server{Addr: addr, Handler: web.Handler(s, c), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second}
		return srv.ListenAndServe()
	default:
		return fmt.Errorf("unknown command %q", cmd)
	}
}

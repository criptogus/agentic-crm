package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"github.com/criptogus/agentic-crm/internal/agent"
	"github.com/criptogus/agentic-crm/internal/crm"
	"github.com/criptogus/agentic-crm/internal/web"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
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
		return fmt.Errorf("usage: crm init|mcp|call|work|serve|doctor|search|export|backup-keygen|backup|verify-backup|restore --workspace DIR [--config FILE] [--query TEXT] [--port 7331]")
	}
	cmd := os.Args[1]
	if cmd == "backup-keygen" || cmd == "backup" || cmd == "verify-backup" || cmd == "restore" {
		return ownerBackup(cmd, os.Args[2:])
	}
	f := flag.NewFlagSet(cmd, flag.ContinueOnError)
	dir := f.String("workspace", "data", "private CRM workspace")
	cfg := f.String("config", "", "brain config; defaults to workspace/config.json")
	query := f.String("query", "", "search text")
	tool := f.String("tool", "", "tool name for call; JSON arguments are read from stdin")
	policyPath := f.String("policy", "", "owner-controlled policy file; token from CRM_AGENT_TOKEN")
	once := f.Bool("once", false, "run one worker cycle and exit")
	interval := f.Duration("interval", 60*time.Second, "worker polling interval (1s to 1h)")
	maxJobs := f.Int("max-jobs", 5, "maximum local draft jobs per worker cycle (1..10)")
	port := f.Int("port", 7331, "loopback port")
	if e := f.Parse(os.Args[2:]); e != nil {
		return e
	}
	if *policyPath == "" {
		candidate := filepath.Join(*dir, "policy.json")
		if _, err := os.Lstat(candidate); err == nil {
			*policyPath = candidate
		} else if !os.IsNotExist(err) {
			return err
		}
	}
	var policy *agent.Policy
	var principal *agent.Principal
	if *policyPath != "" {
		var err error
		policy, err = agent.LoadPolicy(*policyPath)
		if err != nil {
			return err
		}
		if cmd != "serve" {
			principal, err = policy.Authenticate(os.Getenv("CRM_AGENT_TOKEN"))
			if err != nil {
				return err
			}
		}
		if cmd != "serve" && cmd != "mcp" && cmd != "call" && cmd != "work" {
			return fmt.Errorf("policy mode supports only serve, mcp, call and work; use scoped tools")
		}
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
	case "work":
		if *interval < time.Second || *interval > time.Hour || *maxJobs < 1 || *maxJobs > 10 {
			return fmt.Errorf("interval must be 1s..1h and max-jobs 1..10")
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		svc := agent.Service{Store: s, Brain: c, Principal: principal}
		for {
			result := svc.Cycle(agent.CycleInput{MaxJobs: *maxJobs})
			if result.OK {
				backup := svc.ScheduledBackup(time.Now().UTC())
				if !backup.OK {
					result = backup
				} else if m, ok := backup.Data.(*crm.Manifest); ok && m != nil {
					fmt.Fprintln(os.Stderr, "backup created:", m.File)
				}
			}
			if len(c.Webhooks) > 0 {
				if _, err := s.DeliverWebhooks(c, &http.Client{Timeout: 5 * time.Second}); err != nil {
					fmt.Fprintln(os.Stderr, "webhook delivery:", err)
				}
			}
			if e := encode(result); e != nil {
				return e
			}
			if *once {
				if !result.OK {
					return fmt.Errorf("worker cycle failed: %s", result.Error.Code)
				}
				return nil
			}
			if !result.OK && (result.Error.Code == "forbidden" || result.Error.Code == "approval_required") {
				return fmt.Errorf("worker authority denied: %s", result.Error.Code)
			}
			timer := time.NewTimer(*interval)
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil
			case <-timer.C:
			}
		}
	case "mcp":
		return agent.NewMCP(agent.Service{Store: s, Brain: c, Principal: principal}).Run(context.Background(), &mcp.StdioTransport{})
	case "call":
		raw, e := io.ReadAll(io.LimitReader(os.Stdin, (1<<20)+1))
		if e != nil {
			return e
		}
		if len(raw) > 1<<20 {
			return fmt.Errorf("arguments exceed 1 MiB")
		}
		result := (agent.Service{Store: s, Brain: c, Principal: principal}).Call(*tool, raw)
		if e := encode(result); e != nil {
			return e
		}
		if !result.OK {
			return fmt.Errorf("tool failed: %s", result.Error.Code)
		}
		return nil
	case "export":
		v, e := s.Export()
		if e != nil {
			return e
		}
		return encode(v)
	case "serve":
		addr := fmt.Sprintf("127.0.0.1:%d", *port)
		log.Printf("Agentic CRM alpha: http://%s (local owner only; no outbound sending)", addr)
		srv := http.Server{Addr: addr, Handler: web.HandlerWithPolicy(s, c, policy), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second}
		return srv.ListenAndServe()
	default:
		return fmt.Errorf("unknown command %q", cmd)
	}
}

// ownerBackup runs owner-only backup commands as the OS owner, outside agent tokens.
func ownerBackup(cmd string, args []string) error {
	f := flag.NewFlagSet(cmd, flag.ContinueOnError)
	dir := f.String("workspace", "data", "CRM workspace (backup) or new empty target (restore)")
	from := f.String("from", "", "sealed .tar.gz.age file (verify-backup, restore)")
	identity := f.String("identity", "", "file holding the owner's age private key (verify-backup, restore)")
	out := f.String("out", "", "write the private key to this new file (backup-keygen)")
	if e := f.Parse(args); e != nil {
		return e
	}
	encode := func(v any) error { enc := json.NewEncoder(os.Stdout); enc.SetIndent("", "  "); return enc.Encode(v) }
	switch cmd {
	case "backup-keygen":
		if *out == "" {
			return fmt.Errorf("--out FILE required; store it outside this machine (password manager or offline)")
		}
		id, recipient, e := crm.Keygen()
		if e != nil {
			return e
		}
		file, e := os.OpenFile(*out, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			return e
		}
		fmt.Fprintf(file, "# agentic-crm backup key, created %s\n# public key: %s\n%s\n", time.Now().UTC().Format(time.RFC3339), recipient, id)
		if e = file.Close(); e != nil {
			return e
		}
		return encode(map[string]string{"recipient": recipient, "private_key_file": *out, "next": "Put the recipient in config.json backup.recipients. Move the private key file off this machine; without it backups cannot be restored."})
	case "backup":
		c, e := crm.LoadConfig(filepath.Join(*dir, "config.json"))
		if e != nil {
			return e
		}
		s, e := crm.Open(filepath.Join(*dir, "crm.db"))
		if e != nil {
			return e
		}
		defer s.DB.Close()
		m, e := crm.Backup(s, c, time.Now().UTC())
		if e != nil {
			return e
		}
		return encode(m)
	case "verify-backup":
		v, e := crm.VerifyBackup(*from, *identity)
		if e != nil {
			return e
		}
		return encode(v)
	case "restore":
		v, e := crm.Restore(*from, *identity, *dir)
		if e != nil {
			return e
		}
		return encode(v)
	}
	return nil
}

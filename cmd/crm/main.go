package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/criptogus/agentic-crm/internal/agent"
	"github.com/criptogus/agentic-crm/internal/crm"
	"github.com/criptogus/agentic-crm/internal/web"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func main() {
	if e := run(); e != nil && !errors.Is(e, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}

func readPrivateTokenFile(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("token file must be a regular file")
	}
	if info.Mode().Perm()&0o077 != 0 {
		return "", errors.New("token file must be private (mode 0600)")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	tok := strings.TrimSpace(string(raw))
	if tok == "" {
		return "", errors.New("agent token is empty")
	}
	return tok, nil
}

func run() error {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "--help", "-h", "help":
			fmt.Println("Agentic CRM — structured CRM for AI agents\nUsage: crm <command> [options]\nCommands: setup init mcp call serve work doctor search export reference version\nOwner tools: import-suggest import shadow-report assign-ids backup-keygen backup verify-backup restore subject-export subject-erase\nUse crm <command> -h for command options.")
			return nil
		case "version", "--version":
			fmt.Println("agentic-crm " + agent.Version())
			return nil
		}
	}

	if len(os.Args) < 2 {
		return fmt.Errorf("usage: crm setup|init|mcp|call|work|serve|doctor|search|export|backup-keygen|backup|verify-backup|restore|subject-export|subject-erase|import-suggest|import|shadow-report|assign-ids --workspace DIR [--token-file FILE] [--config FILE]")
	}
	cmd := os.Args[1]
	if cmd == "setup" {
		return runSetup(os.Args[2:])
	}
	if cmd == "backup-keygen" || cmd == "backup" || cmd == "verify-backup" || cmd == "restore" {
		return ownerBackup(cmd, os.Args[2:])
	}
	if cmd == "subject-export" || cmd == "subject-erase" {
		return ownerSubject(cmd, os.Args[2:])
	}
	if cmd == "reference" {
		ref, err := agent.ToolReference()
		if err != nil {
			return err
		}
		fmt.Print(ref)
		return nil
	}
	if cmd == "import-suggest" || cmd == "import" || cmd == "shadow-report" || cmd == "assign-ids" {
		return ownerData(cmd, os.Args[2:])
	}
	f := flag.NewFlagSet(cmd, flag.ContinueOnError)
	dir := f.String("workspace", "data", "private CRM workspace")
	cfg := f.String("config", "", "brain config; defaults to workspace/config.json")
	requireProfile := f.String("require-profile", "", "doctor: require agent-full configuration readiness")
	query := f.String("query", "", "search text")
	tool := f.String("tool", "", "tool name for call; JSON arguments are read from stdin")
	policyPath := f.String("policy", "", "owner-controlled policy file")
	tokenFile := f.String("token-file", "", "mode-0600 file holding the agent token (preferred over CRM_AGENT_TOKEN)")
	once := f.Bool("once", false, "run one worker cycle and exit")
	interval := f.Duration("interval", 60*time.Second, "worker polling interval (1s to 1h)")
	maxActions := f.Int("max-actions", 5, "maximum scheduled actions per worker cycle (1..10)")
	maxJobsAlias := f.Int("max-jobs", 0, "alias for --max-actions")
	port := f.Int("port", 7331, "loopback port")
	remote := f.String("remote", "", "mcp/call: forward tools to a crm serve URL (isolated mode; needs --token-file, never opens the workspace)")
	if e := f.Parse(os.Args[2:]); e != nil {
		if errors.Is(e, flag.ErrHelp) {
			return nil
		}
		return e
	}
	if *requireProfile != "" && (cmd != "doctor" || *requireProfile != "agent-full") {
		return errors.New("--require-profile agent-full is supported only by doctor")
	}
	if *remote != "" {
		return runRemote(cmd, *remote, *tokenFile, *tool)
	}
	if *maxJobsAlias != 0 {
		*maxActions = *maxJobsAlias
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
		if cmd != "serve" && cmd != "doctor" {
			token := os.Getenv("CRM_AGENT_TOKEN")
			if *tokenFile != "" {
				token, err = readPrivateTokenFile(*tokenFile)
				if err != nil {
					return err
				}
			}
			principal, err = policy.Authenticate(token)
			if err != nil {
				return err
			}
		}
		if cmd != "serve" && cmd != "mcp" && cmd != "call" && cmd != "work" && cmd != "doctor" {
			return fmt.Errorf("policy mode supports only serve, mcp, call, work and doctor; use scoped tools")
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
			report := map[string]any{"mode": c.Mode, "read_only": v.ReadOnly, "entities": len(v.Entities), "issues": v.Issues, "external_writes": false, "outbound_sending": false}
			if ids, err := crm.AssignIDs(c, false, false); err == nil {
				report["identity"] = map[string]any{"notes": ids.Notes, "without_id": ids.WithoutID, "duplicate_ids": ids.DuplicateIDs, "identity_sources": v.IdentitySources, "fix": "crm assign-ids --workspace DIR [--apply]"}
			}
			var covStore *crm.Store
			if dbPath := filepath.Join(*dir, "crm.db"); fileExists(dbPath) {
				if st, err := crm.Open(dbPath); err == nil {
					covStore = st
					defer st.DB.Close()
				}
			}
			var withConf []string
			if policy != nil {
				withConf = []string{}
				for _, p := range policy.Principals {
					if p.Scopes["brain:read_confidential"] == "allow" {
						withConf = append(withConf, p.ID)
					}
				}
			}
			sort.Strings(withConf)
			report["coverage"] = crm.BuildCoverage(c, v, covStore, nil, policy == nil, withConf)
			report["modules"] = map[string]bool{}
			for _, m := range crm.KnownModules {
				report["modules"].(map[string]bool)[m] = c.ModuleOn(m)
			}
			if policy != nil {
				known := map[string]string{}
				for _, p := range policy.Principals {
					known[p.ID] = p.Role
				}
				pol := map[string]any{"principals": len(policy.Principals)}
				if dbPath := filepath.Join(*dir, "crm.db"); fileExists(dbPath) {
					if st, err := crm.Open(dbPath); err == nil {
						unknown := map[string]int{}
						if deals, err := st.Deals(); err == nil {
							for _, d := range deals {
								if _, ok := known[d.Owner]; d.Owner != "" && !ok && d.Owner != "local-owner" && d.Owner != "import" {
									unknown[d.Owner]++
								}
							}
						}
						st.DB.Close()
						pol["opportunity_owners_not_in_policy"] = unknown
					}
				}
				report["policy"] = pol
			}
			profileReady := true
			if *requireProfile == "agent-full" {
				profile := c.FullProfileReadiness(v)
				report["profile_readiness"] = profile
				profileReady = profile.Ready
			}
			e = encode(report)
			if e != nil {
				return e
			}
			if !profileReady {
				return errors.New("agent-full configuration is not ready; inspect profile_readiness.blockers")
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
	workspaceInfo, workspaceErr := os.Stat(*dir)
	if workspaceErr != nil || !workspaceInfo.IsDir() {
		return errors.New("workspace unavailable: initialize explicitly or restore the configured directory")
	}
	s, e := crm.Open(filepath.Join(*dir, "crm.db"))
	if e != nil {
		return e
	}
	defer s.DB.Close()
	switch cmd {
	case "work":
		if *interval < time.Second || *interval > time.Hour || *maxActions < 1 || *maxActions > 10 {
			return fmt.Errorf("interval must be 1s..1h and max-actions 1..10")
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		svc := agent.Service{Store: s, Brain: c, Principal: principal}
		httpClient := &http.Client{Timeout: 5 * time.Second}
		for {
			result := svc.WorkerCycle(agent.CycleInput{MaxActions: *maxActions})
			if result.OK {
				backup := svc.ScheduledBackup(time.Now().UTC())
				if !backup.OK {
					result = backup
				} else if m, ok := backup.Data.(*crm.Manifest); ok && m != nil {
					fmt.Fprintln(os.Stderr, "backup created:", m.File)
				}
			}
			if len(c.Webhooks) > 0 {
				if _, err := s.DeliverWebhooks(c, httpClient); err != nil {
					fmt.Fprintln(os.Stderr, "webhook delivery:", err)
				}
			}
			if c.Wake != nil && result.OK {
				if _, err := s.DeliverWake(c, time.Now().UTC(), httpClient); err != nil {
					fmt.Fprintln(os.Stderr, "wake delivery:", err)
				}
			}
			if e := json.NewEncoder(os.Stdout).Encode(result); e != nil {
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
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return agent.NewMCP(agent.Service{Store: s, Brain: c, Principal: principal}).Run(ctx, &mcp.StdioTransport{})
	case "call":
		raw, e := io.ReadAll(io.LimitReader(os.Stdin, (1<<20)+1))
		if e != nil {
			return e
		}
		if len(raw) > 1<<20 {
			return fmt.Errorf("arguments exceed 1 MiB")
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		result := (agent.Service{Store: s, Brain: c, Principal: principal}).CallContext(ctx, *tool, raw)
		if e := json.NewEncoder(os.Stdout).Encode(result); e != nil {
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
		log.Printf("Agentic CRM: http://%s (local owner only; no outbound sending)", addr)
		srv := http.Server{Addr: addr, Handler: web.HandlerWithPolicy(s, c, policy), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 35 * time.Second, IdleTimeout: 60 * time.Second}
		return srv.ListenAndServe()
	default:
		return fmt.Errorf("unknown command %q", cmd)
	}
}

// ownerBackup runs owner-only backup commands as the OS owner, outside agent tokens.
func ownerBackup(cmd string, args []string) error {
	f := flag.NewFlagSet(cmd, flag.ContinueOnError)
	dir := f.String("workspace", "data", "CRM workspace (backup) or new empty target (restore)")
	offline := false
	if cmd == "verify-backup" {
		f.BoolVar(&offline, "offline", false, "Check archive and SQLite only using --identity - from stdin, without external sources")
	}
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
		if offline {
			if *identity != "-" || *from == "" {
				return errors.New("offline verification requires --from ARCHIVE --identity - (pipe the identity on stdin)")
			}
			if stat, e := os.Stdin.Stat(); e != nil || stat.Mode()&os.ModeCharDevice != 0 {
				return errors.New("pipe the identity from a trusted local secret manager")
			}
			report, e := crm.VerifyRecovery(*from, os.Stdin)
			if e != nil {
				return e
			}
			return encode(report)
		}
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

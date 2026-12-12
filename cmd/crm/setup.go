package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/criptogus/agentic-crm/internal/agent"
	"github.com/criptogus/agentic-crm/internal/crm"
)

var agentIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

func validAgentID(id string) bool {
	return agentIDPattern.MatchString(id) && !strings.Contains(id, "..")
}

func randomToken() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}

func copyExecutable(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0700)
	if err != nil {
		return err
	}
	if _, err = io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err = out.Sync(); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

type agentSpec struct {
	id         string
	role       string
	person     string
	team       string
	visibility string
}

func runSetup(args []string) error {
	f := flag.NewFlagSet("setup", flag.ContinueOnError)
	workspace := f.String("workspace", "", "New private workspace directory (required)")
	profile := f.String("profile", "core", "core (default modules) or agent-full (all modules; preserves approval policy)")
	brainConfig := f.String("brain-config", "", "Existing approved Markdown or JSON brain config (read-only)")
	nativeTasks := f.Bool("native-tasks", false, "Own tasks natively when connected brain has no task system")
	workerInterval := f.String("worker-interval", "60s", "Background polling interval (1s..1h)")
	agentsArg := f.String("agents", "", "Agents as id:role[:person[:team[:visibility]]]; omit for single grokbot identity")
	wakeURL := f.String("wake-url", "", "Optional loopback HTTP URL for event-driven GrokBot wake-ups")
	wakeCooldown := f.Int("wake-cooldown-seconds", 900, "Minimum seconds between identical wake digests")
	backupDir := f.String("backup-dir", "", "Separate folder (e.g. Dropbox/OneDrive/Google Drive sync folder) for encrypted backups")
	backupRecipient := f.String("backup-recipient", "", "Owner age public key (age1...)")
	backupInterval := f.Int("backup-interval-hours", 24, "Automatic backup interval in hours")
	noWorker := f.Bool("no-worker", false, "Provision without starting the background worker")
	mode := f.String("mode", "approval", "approval (a person approves each outbound message in the owner console) or autonomous (agents send on their own within outbound rules)")
	language := f.String("language", "en", "Language of the owner console and recovery guidance: en or pt-BR")
	consolePort := f.Int("console-port", 7331, "Loopback port printed for the owner console (crm serve)")
	if err := f.Parse(args); err != nil {
		return err
	}
	if *profile != "core" && *profile != "agent-full" {
		return errors.New("--profile must be core or agent-full")
	}
	if strings.TrimSpace(*workspace) == "" {
		return errors.New("--workspace is required")
	}
	if *mode != "approval" && *mode != "autonomous" {
		return errors.New("--mode must be approval or autonomous")
	}
	if *language != "en" && *language != "pt-BR" {
		return errors.New("--language must be en or pt-BR")
	}
	root, err := filepath.Abs(*workspace)
	if err != nil {
		return err
	}
	if entries, err := os.ReadDir(root); err == nil && len(entries) > 0 {
		return errors.New("workspace must be new or empty; existing state is never overwritten")
	}

	var connected map[string]any
	if *brainConfig != "" {
		cfgPath, err := filepath.Abs(*brainConfig)
		if err != nil {
			return err
		}
		raw, err := os.ReadFile(cfgPath)
		if err != nil {
			return err
		}
		if err = json.Unmarshal(raw, &connected); err != nil {
			return err
		}
		if connected["mode"] != "markdown" && connected["mode"] != "json" {
			return errors.New("connected configuration must use markdown or json mode; omit --brain-config for native mode")
		}
		rootRel, _ := connected["root"].(string)
		if !filepath.IsAbs(rootRel) {
			rootRel = filepath.Join(filepath.Dir(cfgPath), rootRel)
		}
		absBrain, err := filepath.Abs(rootRel)
		if err != nil {
			return err
		}
		connected["root"] = absBrain
		tasksMap, _ := connected["tasks"].(map[string]any)
		taskMode, _ := tasksMap["mode"].(string)
		if taskMode == "json" {
			tp, _ := tasksMap["path"].(string)
			if !filepath.IsAbs(tp) {
				tp = filepath.Join(filepath.Dir(cfgPath), tp)
			}
			absTP, err := filepath.Abs(tp)
			if err != nil {
				return err
			}
			tasksMap["path"] = absTP
		}
		if *nativeTasks {
			if taskMode == "json" {
				return errors.New("cannot replace an external task provider with native tasks")
			}
			connected["tasks"] = map[string]any{"mode": "native"}
			taskMode = "native"
		}
		if taskMode != "native" && taskMode != "json" {
			return errors.New("full activation requires canonical task authority: configure tasks.mode=json or pass --native-tasks")
		}
	}

	specs := []agentSpec{}
	seen := map[string]bool{}
	if strings.TrimSpace(*agentsArg) == "" {
		specs = append(specs, agentSpec{id: "grokbot"})
		seen["grokbot"] = true
	} else {
		for _, item := range strings.Split(*agentsArg, ",") {
			item = strings.TrimSpace(item)
			if item == "" {
				continue
			}
			parts := strings.Split(item, ":")
			if len(parts) < 2 || len(parts) > 5 {
				return fmt.Errorf("invalid agent %q: use id:role[:person[:team[:visibility]]]", item)
			}
			sp := agentSpec{id: parts[0], role: parts[1]}
			if len(parts) > 2 {
				sp.person = parts[2]
			}
			if len(parts) > 3 {
				sp.team = parts[3]
			}
			if len(parts) > 4 {
				sp.visibility = parts[4]
			}
			if !validAgentID(sp.id) || sp.id == "local-owner" || sp.id == "worker" || seen[sp.id] {
				return fmt.Errorf("invalid or reserved agent ID %q", sp.id)
			}
			if _, ok := agent.Roles[sp.role]; !ok {
				return fmt.Errorf("unknown role %q in %q", sp.role, item)
			}
			if sp.visibility != "" && sp.visibility != "own" && sp.visibility != "team" && sp.visibility != "all" {
				return fmt.Errorf("invalid visibility in %q: expected own, team or all", item)
			}
			if len(sp.person) > 100 || len(sp.team) > 100 {
				return fmt.Errorf("person/team exceeds 100 characters in %q", item)
			}
			seen[sp.id] = true
			specs = append(specs, sp)
		}
		if len(specs) == 0 {
			return errors.New("at least one valid agent required in --agents")
		}
	}
	// The owner's approval credential: a person uses it in the owner console or
	// CLI. It never gets an MCP configuration, so agents are not wired to it.
	ownerID := ""
	hasApprover := false
	for _, sp := range specs {
		if sp.role == "approver" {
			hasApprover = true
			ownerID = sp.id
		}
	}
	if !hasApprover {
		ownerID = "owner"
		if seen[ownerID] {
			ownerID = "owner-approver"
		}
		if seen[ownerID] {
			return errors.New("agent IDs owner and owner-approver are reserved for the owner approval credential")
		}
		specs = append(specs, agentSpec{id: ownerID, role: "approver"})
	}
	specs = append(specs, agentSpec{id: "worker", role: "worker"})

	var absBackupDir string
	if *backupDir != "" {
		absBackupDir, err = filepath.Abs(*backupDir)
		if err != nil {
			return err
		}
		for _, pair := range [][2]string{{root, absBackupDir}, {absBackupDir, root}} {
			rel, relErr := filepath.Rel(pair[0], pair[1])
			if relErr == nil && (rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))) {
				return errors.New("backup folder must be separate from the workspace; never sync the live workspace")
			}
		}
	}

	exe, err := os.Executable()
	if err != nil {
		return err
	}
	exe, err = filepath.EvalSymlinks(exe)
	if err != nil {
		return err
	}

	if err = os.MkdirAll(filepath.Join(root, "bin"), 0700); err != nil {
		return err
	}
	if err = os.Chmod(root, 0700); err != nil {
		return err
	}
	installedBin := filepath.Join(root, "bin", "crm")
	if err = copyExecutable(exe, installedBin); err != nil {
		return err
	}
	if err = crm.Init(root); err != nil {
		return err
	}

	cfgPath := filepath.Join(root, "config.json")
	var cfgMap map[string]any
	if connected != nil {
		cfgMap = connected
	} else {
		raw, err := os.ReadFile(cfgPath)
		if err != nil {
			return err
		}
		if err = json.Unmarshal(raw, &cfgMap); err != nil {
			return err
		}
	}
	if *profile == "agent-full" {
		modules, _ := cfgMap["modules"].(map[string]any)
		if modules == nil {
			modules = map[string]any{}
		}
		for _, name := range crm.KnownModules {
			modules[name] = true
		}
		cfgMap["modules"] = modules
	}
	execution, _ := cfgMap["execution"].(map[string]any)
	if execution == nil {
		execution = map[string]any{}
	}
	execution["mode"] = *mode
	cfgMap["execution"] = execution
	if *language != "en" {
		cfgMap["language"] = *language
	}
	if *wakeURL != "" {
		cfgMap["wake"] = map[string]any{"url": *wakeURL, "cooldown_seconds": *wakeCooldown}
	}

	var backupReport map[string]any
	if absBackupDir != "" {
		recipient := strings.TrimSpace(*backupRecipient)
		privateKeyPath := "kept by owner"
		ownerAction := "Keep the private key off this machine."
		if recipient == "" {
			keyFile := filepath.Join(root, "MOVE-THIS-backup-private.key")
			id, pub, err := crm.Keygen()
			if err != nil {
				return err
			}
			f, err := os.OpenFile(keyFile, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if err != nil {
				return err
			}
			fmt.Fprintf(f, "# agentic-crm backup key, created %s\n# public key: %s\n%s\n", time.Now().UTC().Format(time.RFC3339), pub, id)
			if err = f.Close(); err != nil {
				return err
			}
			recipient = pub
			privateKeyPath = keyFile
			ownerAction = "Move the private key file to a password manager or offline storage and delete it here; without it no backup can be restored."
		}
		cfgMap["backup"] = map[string]any{
			"dir":            absBackupDir,
			"recipients":     []string{recipient},
			"interval_hours": *backupInterval,
		}
		backupReport = map[string]any{
			"mode":             "sync_folder",
			"dir":              absBackupDir,
			"recipient":        recipient,
			"private_key_file": privateKeyPath,
			"owner_action":     ownerAction,
		}
	}

	rawCfg, err := json.MarshalIndent(cfgMap, "", "  ")
	if err != nil {
		return err
	}
	if err = os.WriteFile(cfgPath, rawCfg, 0600); err != nil {
		return err
	}

	tokensDir := filepath.Join(root, "tokens")
	if err = os.MkdirAll(tokensDir, 0700); err != nil {
		return err
	}
	principals := make([]map[string]any, 0, len(specs))
	agentsSummary := map[string]any{}
	var primaryTokenPath string
	for i, sp := range specs {
		tok, err := randomToken()
		if err != nil {
			return err
		}
		tokenPath := filepath.Join(tokensDir, sp.id+".token")
		if sp.id == "grokbot" {
			tokenPath = filepath.Join(root, "grokbot.token")
		}
		if err = os.WriteFile(tokenPath, []byte(tok+"\n"), 0600); err != nil {
			return err
		}
		if i == 0 {
			primaryTokenPath = tokenPath
		}
		sum := sha256.Sum256([]byte(tok))
		entry := map[string]any{
			"id":           sp.id,
			"token_sha256": hex.EncodeToString(sum[:]),
			"scopes":       map[string]string{},
		}
		if sp.role != "" {
			entry["role"] = sp.role
		} else {
			sc := map[string]string{}
			for _, name := range agent.AllScopes {
				sc[name] = "allow"
			}
			entry["scopes"] = sc
		}
		if sp.person != "" {
			entry["person"] = sp.person
		}
		if sp.team != "" {
			entry["team"] = sp.team
		}
		if sp.visibility != "" {
			entry["visibility"] = sp.visibility
		}
		principals = append(principals, entry)
		info := map[string]any{"role": firstNonEmptyStr(sp.role, "full-owner-agent")}
		if sp.person != "" {
			info["person"] = sp.person
		}
		if sp.team != "" {
			info["team"] = sp.team
		}
		if sp.visibility != "" {
			info["visibility"] = sp.visibility
		}
		agentsSummary[sp.id] = info

		if sp.role != "worker" && sp.role != "approver" {
			mcpCfg := map[string]any{
				"mcpServers": map[string]any{
					"agentic-crm": map[string]any{
						"command": installedBin,
						"args":    []string{"mcp", "--workspace", root, "--token-file", tokenPath},
					},
				},
			}
			mcpBytes, _ := json.MarshalIndent(mcpCfg, "", "  ")
			if sp.id == "grokbot" {
				if err = os.WriteFile(filepath.Join(root, "mcp.json"), mcpBytes, 0600); err != nil {
					return err
				}
			} else {
				if err = os.WriteFile(filepath.Join(tokensDir, sp.id+".mcp.json"), mcpBytes, 0600); err != nil {
					return err
				}
			}
		}
	}
	// If --agents was used (no grokbot principal), write primary agent's config to mcp.json as convenience.
	if _, err := os.Stat(filepath.Join(root, "mcp.json")); os.IsNotExist(err) {
		mcpCfg := map[string]any{
			"mcpServers": map[string]any{
				"agentic-crm": map[string]any{
					"command": installedBin,
					"args":    []string{"mcp", "--workspace", root, "--token-file", primaryTokenPath},
				},
			},
		}
		mcpBytes, _ := json.MarshalIndent(mcpCfg, "", "  ")
		if err = os.WriteFile(filepath.Join(root, "mcp.json"), mcpBytes, 0600); err != nil {
			return err
		}
	}

	policyBytes, _ := json.MarshalIndent(map[string]any{"principals": principals}, "", "  ")
	policyFile := filepath.Join(root, "policy.json")
	if err = os.WriteFile(policyFile, policyBytes, 0600); err != nil {
		return err
	}

	loadedCfg, err := crm.LoadConfig(cfgPath)
	if err != nil {
		return err
	}
	loadedPolicy, err := agent.LoadPolicy(policyFile)
	if err != nil {
		return err
	}
	primaryToken, err := readPrivateTokenFile(primaryTokenPath)
	if err != nil {
		return err
	}
	primaryPrincipal, err := loadedPolicy.Authenticate(primaryToken)
	if err != nil {
		return err
	}
	store, err := crm.Open(filepath.Join(root, "crm.db"))
	if err != nil {
		return err
	}
	defer store.DB.Close()

	svc := agent.Service{Store: store, Brain: loadedCfg, Principal: primaryPrincipal}
	ready := svc.Readiness()
	if ready["core_ready"] != true || ready["brain_available"] != true || ready["tasks_available"] != true {
		return errors.New("provider readiness failed; review configuration")
	}

	var profileReadiness *crm.ProfileReadiness
	if *profile == "agent-full" {
		scan, scanErr := crm.ScanBrain(loadedCfg)
		if scanErr != nil {
			return scanErr
		}
		v := loadedCfg.FullProfileReadiness(scan)
		profileReadiness = &v
	}

	workerStarted := false
	if !*noWorker {
		logFile, err := os.OpenFile(filepath.Join(root, "worker.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		workerTokenPath := filepath.Join(tokensDir, "worker.token")
		proc := exec.Command(installedBin, "work", "--workspace", root, "--token-file", workerTokenPath, "--interval", *workerInterval, "--max-actions", "5")
		proc.Stdout = logFile
		proc.Stderr = logFile
		detachProcess(proc)
		if err = proc.Start(); err != nil {
			logFile.Close()
			return err
		}
		logFile.Close()

		deadline := time.Now().Add(15 * time.Second)
		for time.Now().Before(deadline) {
			ready = svc.Readiness()
			if hb, _ := ready["background_worker_last_cycle"].(string); hb != "" {
				workerStarted = true
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		if !workerStarted {
			_ = proc.Process.Kill()
			return errors.New("no worker heartbeat received; inspect worker.log")
		}
		if err = os.WriteFile(filepath.Join(root, "worker.pid"), []byte(strconv.Itoa(proc.Process.Pid)+"\n"), 0600); err != nil {
			return err
		}
	}

	report := map[string]any{
		"profile":           *profile,
		"backup":            backupReport,
		"repository":        "https://github.com/criptogus/agentic-crm",
		"workspace":         root,
		"binary":            installedBin,
		"mcp_config":        filepath.Join(root, "mcp.json"),
		"agent_mcp_configs": tokensDir,
		"worker_started":    workerStarted,
		"readiness":         ready,
		"agents":            agentsSummary,
		"execution_mode":    *mode,
		"owner_approval": map[string]any{
			"token_file": filepath.Join(tokensDir, ownerID+".token"),
			"console":    fmt.Sprintf("%s serve --workspace %s --port %d, then open http://127.0.0.1:%d", installedBin, root, *consolePort, *consolePort),
			"owner_action": "This credential is for a person, not an agent. Open the owner console, paste it once, and approve or reject the exact text of each message. " +
				"Keep it out of agent configurations; for a hard guarantee run agents in isolated mode so they cannot read this workspace.",
		},
		"host_next_step": "Register mcp.json (or per-agent <id>.mcp.json) in your MCP runtime (GrokBot, Claude, Codex, Hermes or another client). Follow adapters/README.md and docs/AGENT-FULL-PROFILE.md. Never give the owner approval token to an agent.",
	}
	if profileReadiness != nil {
		report["profile_readiness"] = profileReadiness
	}
	reportBytes, _ := json.MarshalIndent(report, "", "  ")
	if err = os.WriteFile(filepath.Join(root, "setup-report.json"), reportBytes, 0600); err != nil {
		return err
	}
	fmt.Println(string(reportBytes))
	return nil
}

func firstNonEmptyStr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

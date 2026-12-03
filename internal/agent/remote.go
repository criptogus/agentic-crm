package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// RemoteCaller forwards tool calls to a `crm serve` process over HTTP with a
// bearer token. Used by `crm mcp --remote`: the agent process holds only its
// token and never opens the workspace, database or brain files (isolated mode).
func RemoteCaller(base, token string, client *http.Client) (Caller, error) {
	u, e := url.Parse(strings.TrimRight(base, "/"))
	if e != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, errors.New("remote must be an http(s) URL of crm serve")
	}
	if u.Scheme == "http" {
		h := u.Hostname()
		if h != "127.0.0.1" && h != "localhost" && h != "::1" && !strings.HasSuffix(h, ".sock") {
			return nil, errors.New("plain http is allowed only on loopback; use https for other hosts")
		}
	}
	if token == "" {
		return nil, errors.New("agent token required")
	}
	if client == nil {
		client = &http.Client{Timeout: 45 * time.Second}
	}
	return func(ctx context.Context, name string, raw json.RawMessage) Result {
		req, e := http.NewRequestWithContext(ctx, http.MethodPost, u.String()+"/api/tools/"+url.PathEscape(name), bytes.NewReader(raw))
		if e != nil {
			return failure("operation_failed", e.Error(), "Check the remote URL.")
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		resp, e := client.Do(req)
		if e != nil {
			r := failure("unavailable", "CRM service unreachable: "+e.Error(), "Check that crm serve is running; retry the same command key.")
			r.Error.Retryable = true
			return r
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
		var out Result
		if json.Unmarshal(body, &out) != nil {
			if resp.StatusCode == http.StatusUnauthorized {
				return failure("forbidden", "token rejected by CRM service", "Use the token file the owner issued for this agent.")
			}
			return failure("operation_failed", fmt.Sprintf("unexpected response %d", resp.StatusCode), "Check the CRM service logs.")
		}
		return out
	}, nil
}

// NewRemoteMCP exposes the same tools as NewMCP, forwarded to a remote service.
func NewRemoteMCP(call Caller) (*mcp.Server, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	result := call(ctx, "crm_status", json.RawMessage(`{"section":"capabilities"}`))
	if !result.OK {
		return nil, errors.New("remote capability discovery failed")
	}
	raw, err := json.Marshal(result.Data)
	if err != nil {
		return nil, err
	}
	var caps struct {
		Tools []string `json:"tools"`
	}
	if err = json.Unmarshal(raw, &caps); err != nil || len(caps.Tools) == 0 {
		return nil, errors.New("remote capabilities missing tools")
	}
	modules := map[string]bool{}
	for _, tool := range caps.Tools {
		if module := toolModule[tool]; module != "" {
			modules[module] = true
		}
	}
	server := mcp.NewServer(&mcp.Implementation{Name: "agentic-crm", Version: "0.12.0-alpha"}, &mcp.ServerOptions{Instructions: mcpInstructions + " This process is a remote proxy (isolated mode); read capabilities with crm_status."})
	registerTools(server, call, func(module string) bool { return modules[module] })
	return server, nil
}

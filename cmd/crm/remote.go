package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/criptogus/agentic-crm/internal/agent"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// runRemote is the isolated-mode client: only the agent token file is read.
func runRemote(cmd, remote, tokenFile, tool string) error {
	if tokenFile == "" {
		return fmt.Errorf("--remote requires --token-file")
	}
	token, err := readPrivateTokenFile(tokenFile)
	if err != nil {
		return err
	}
	call, err := agent.RemoteCaller(remote, token, nil)
	if err != nil {
		return err
	}
	switch cmd {
	case "mcp":
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		server, err := agent.NewRemoteMCP(call)
		if err != nil {
			return err
		}
		return server.Run(ctx, &mcp.StdioTransport{})
	case "call":
		raw, err := io.ReadAll(io.LimitReader(os.Stdin, 32<<20))
		if err != nil {
			return err
		}
		if len(raw) == 0 {
			raw = []byte("{}")
		}
		result := call(context.Background(), tool, raw)
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err = enc.Encode(result); err != nil {
			return err
		}
		if !result.OK {
			os.Exit(1)
		}
		return nil
	}
	return fmt.Errorf("--remote supports mcp and call")
}

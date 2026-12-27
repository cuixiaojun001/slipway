package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"
)

var mcpCmd = &cobra.Command{
	Use:   "mcp",
	Short: "Let AI assistants such as Claude Code deploy with Slipway",
	Long: `Let AI assistants such as Claude Code deploy with Slipway.
This runs Slipway as a Model Context Protocol server that the assistant talks to.

Add it to Claude Code with:

  claude mcp add slipway -- slipway mcp`,
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := loadConfig()
		if err != nil {
			return err
		}
		return runMCPServer(context.Background(), newClient(cfg))
	},
}

type projectSummary struct {
	Workspace string `json:"workspace"`
	Name      string `json:"name"`
	Status    string `json:"status"`
	URL       string `json:"url"`
}

type deployInput struct {
	// Absolute path of the project directory to build, or empty when repo is set.
	Path string `json:"path,omitempty" jsonschema:"absolute path of the project directory to deploy"`
	// Public Git repository to deploy instead of a local directory.
	Repo      string `json:"repo,omitempty" jsonschema:"public Git repository URL to deploy instead of path"`
	Name      string `json:"name,omitempty" jsonschema:"override the source directory or repository name"`
	Workspace string `json:"workspace,omitempty" jsonschema:"personal or team. Existing projects must match this workspace when specified."`
}

type deployOutput struct {
	Status       string `json:"status"`
	URL          string `json:"url,omitempty"`
	DeploymentID int64  `json:"deploymentId"`
	Error        string `json:"error,omitempty"`
	Log          string `json:"log,omitempty" jsonschema:"tail of the build and deploy log"`
}

type nameInput struct {
	Name string `json:"name" jsonschema:"project name"`
}

type logsInput struct {
	DeploymentID int64 `json:"deploymentId" jsonschema:"deployment id"`
}

type envInput struct {
	Name  string `json:"name" jsonschema:"project name"`
	Key   string `json:"key" jsonschema:"variable name, e.g. OPENAI_API_KEY"`
	Value string `json:"value" jsonschema:"variable value"`
}

type rollbackInput struct {
	Name           string `json:"name" jsonschema:"project name"`
	ToDeploymentID int64  `json:"toDeploymentId,omitempty" jsonschema:"deployment id to roll back to; defaults to the previous running deployment"`
}

func text(s string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: s}}}
}

func runMCPServer(ctx context.Context, c *client) error {
	server := mcp.NewServer(&mcp.Implementation{Name: "slipway", Version: version}, nil)

	mcp.AddTool(server, &mcp.Tool{
		Name:        "list_projects",
		Description: "List Slipway projects with their latest deployment status and URL.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, []projectSummary, error) {
		var ps []project
		if err := c.json(http.MethodGet, "/projects", nil, &ps); err != nil {
			return nil, nil, err
		}
		out := make([]projectSummary, 0, len(ps))
		for _, p := range ps {
			out = append(out, projectSummary{Name: p.Name, Status: p.Status, URL: p.URL, Workspace: p.workspace()})
		}
		return nil, out, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "deploy",
		Description: "Build and deploy a project from a local directory or a public Git repository, waits for it to be live, and returns the URL with the log tail.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in deployInput) (*mcp.CallToolResult, deployOutput, error) {
		var out deployOutput
		if in.Workspace != "" {
			if err := validateWorkspace(in.Workspace); err != nil {
				return nil, out, err
			}
		}
		if err := in.resolve(); err != nil {
			return nil, out, err
		}
		p, err := c.ensureProject(ctx, in.Name, in.Workspace, nil, io.Discard)
		if err != nil {
			return nil, out, err
		}
		d, err := in.start(ctx, c)
		if err != nil {
			return nil, out, err
		}
		out.DeploymentID = d.ID
		var log strings.Builder
		if err := streamLogsTo(ctx, c, d.LogsURL, &log); err != nil {
			return nil, out, err
		}
		if err := c.json(http.MethodGet, fmt.Sprintf("/deployments/%d", d.ID), nil, &d); err != nil {
			return nil, out, err
		}
		out.Status, out.Error, out.Log = d.Status, d.Error, tail(log.String(), 4000)
		if d.Status == "running" {
			out.URL = p.URL
		}
		return nil, out, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "project_status",
		Description: "Show a project's URL, status, recent deployments and environment variable names.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in nameInput) (*mcp.CallToolResult, map[string]any, error) {
		var p project
		if err := c.json(http.MethodGet, "/projects/"+in.Name, nil, &p); err != nil {
			return nil, nil, err
		}
		var ds []deployment
		if err := c.json(http.MethodGet, "/projects/"+in.Name+"/deployments", nil, &ds); err != nil {
			return nil, nil, err
		}
		type envView struct {
			Key    string `json:"key"`
			Source string `json:"source"`
		}
		var env []envView
		_ = c.json(http.MethodGet, "/projects/"+in.Name+"/env", nil, &env)
		if len(ds) > 5 {
			ds = ds[:5]
		}
		return nil, map[string]any{"project": p, "deployments": ds, "env": env}, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "deployment_logs",
		Description: "Return the build and deploy log of one deployment.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in logsInput) (*mcp.CallToolResult, map[string]string, error) {
		var log strings.Builder
		if err := streamLogsTo(ctx, c, fmt.Sprintf("/deployments/%d/logs", in.DeploymentID), &log); err != nil {
			return nil, nil, err
		}
		return nil, map[string]string{"log": tail(log.String(), 12000)}, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "database_create",
		Description: "Create the project's Postgres database; DATABASE_URL is injected on the next deploy.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in nameInput) (*mcp.CallToolResult, map[string]string, error) {
		var out map[string]string
		if err := c.json(http.MethodPost, "/projects/"+in.Name+"/db", nil, &out); err != nil {
			return nil, nil, err
		}
		out["note"] = "DATABASE_URL is injected on the next deploy"
		return nil, out, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "env_set",
		Description: "Set an environment variable such as OPENAI_API_KEY for a project; it is injected on the next deploy.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in envInput) (*mcp.CallToolResult, map[string]string, error) {
		if err := c.json(http.MethodPut, "/projects/"+in.Name+"/env/"+in.Key, map[string]string{"value": in.Value}, nil); err != nil {
			return nil, nil, err
		}
		return nil, map[string]string{"status": "set", "note": "redeploy to apply"}, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "rollback",
		Description: "Redeploy an earlier build of a project and wait for it to be live.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in rollbackInput) (*mcp.CallToolResult, deployOutput, error) {
		var out deployOutput
		var p project
		if err := c.json(http.MethodGet, "/projects/"+in.Name, nil, &p); err != nil {
			return nil, out, err
		}
		body := map[string]any{}
		if in.ToDeploymentID != 0 {
			body["toDeploymentId"] = in.ToDeploymentID
		}
		var d deployment
		if err := c.json(http.MethodPost, "/projects/"+in.Name+"/rollback", body, &d); err != nil {
			return nil, out, err
		}
		out.DeploymentID = d.ID
		var log strings.Builder
		if err := streamLogsTo(ctx, c, d.LogsURL, &log); err != nil {
			return nil, out, err
		}
		if err := c.json(http.MethodGet, fmt.Sprintf("/deployments/%d", d.ID), nil, &d); err != nil {
			return nil, out, err
		}
		out.Status, out.Error, out.Log = d.Status, d.Error, tail(log.String(), 4000)
		if d.Status == "running" {
			out.URL = p.URL
		}
		return nil, out, nil
	})

	return server.Run(ctx, &mcp.StdioTransport{})
}

func tail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return "…" + s[len(s)-n:]
}

// streamLogsTo writes an SSE log stream to w until the deployment log ends.
func streamLogsTo(ctx context.Context, c *client, path string, w io.Writer) error {
	resp, err := c.doWithContext(ctx, http.MethodGet, path, "", nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return readSSE(resp.Body, func(line string) error {
		_, err := fmt.Fprintln(w, line)
		return err
	})
}

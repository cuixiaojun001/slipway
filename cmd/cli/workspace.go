package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/term"
)

const (
	personalWorkspace = "personal"
	teamWorkspace     = "team"
)

func init() {
	deployCmd.Flags().String("workspace", "", "target workspace (personal or team)")
	statusCmd.Flags().String("workspace", "", "show only projects in this workspace (personal or team)")
	for _, cmd := range []*cobra.Command{deployCmd, statusCmd} {
		_ = cmd.RegisterFlagCompletionFunc("workspace", cobra.FixedCompletions(
			[]string{personalWorkspace, teamWorkspace}, cobra.ShellCompDirectiveNoFileComp))
	}
}

func workspaceOption(cmd *cobra.Command) (string, error) {
	if !cmd.Flags().Changed("workspace") {
		return "", nil
	}
	w, err := cmd.Flags().GetString("workspace")
	if err != nil {
		return "", err
	}
	return w, validateWorkspace(w)
}

func validateWorkspace(w string) error {
	if w != personalWorkspace && w != teamWorkspace {
		return fmt.Errorf("invalid workspace %q, choose personal or team", w)
	}
	return nil
}

func (p project) workspace() string {
	if p.Personal {
		return personalWorkspace
	}
	return teamWorkspace
}

// A project's name is unique across the server. Never silently use a project
// from a different workspace, even when the caller has access to both.
func (p project) checkWorkspace(requested string) error {
	if requested != "" && requested != p.workspace() {
		return fmt.Errorf("project %q is in the %s workspace, but you selected %s", p.Name, p.workspace(), requested)
	}
	return nil
}

func interactiveInput(cmd *cobra.Command) io.Reader {
	in, ok := cmd.InOrStdin().(*os.File)
	if !ok || !term.IsTerminal(int(in.Fd())) || os.Getenv("CI") != "" {
		return nil
	}
	out, ok := cmd.OutOrStdout().(*os.File)
	if !ok || !term.IsTerminal(int(out.Fd())) {
		return nil
	}
	return in
}

// Ask only for a new project. A personal access token is an account login,
// while an installation's shared automation token has no personal workspace.
func (c *client) newWorkspace(ctx context.Context, name string, in io.Reader, out io.Writer) (string, error) {
	var auth struct {
		User *struct {
			Email string `json:"email"`
		} `json:"user"`
	}
	if err := c.jsonWithContext(ctx, http.MethodGet, "/auth/status", nil, &auth); err != nil {
		var ae *apiError
		if errors.As(err, &ae) && ae.NotFound() {
			return teamWorkspace, nil // Token-only servers predating account login.
		}
		return "", fmt.Errorf("check available workspaces: %w", err)
	}
	if auth.User == nil || auth.User.Email == "" || auth.User.Email == "automation" {
		return teamWorkspace, nil
	}
	if in == nil {
		return personalWorkspace, nil
	}
	fmt.Fprintf(out, "Choose a workspace for %q.\n  1. Personal (default)\n  2. Team\n", name)
	scanner := bufio.NewScanner(in)
	for {
		fmt.Fprint(out, "Workspace [1/2] ")
		if !scanner.Scan() {
			if err := scanner.Err(); err != nil {
				return "", fmt.Errorf("read workspace: %w", err)
			}
			return "", errors.New("workspace selection cancelled")
		}
		switch strings.ToLower(strings.TrimSpace(scanner.Text())) {
		case "", "1", personalWorkspace:
			return personalWorkspace, nil
		case "2", teamWorkspace:
			return teamWorkspace, nil
		}
		fmt.Fprintln(out, "Enter 1 for personal or 2 for team.")
	}
}

func (c *client) ensureProject(ctx context.Context, name, workspace string, in io.Reader, out io.Writer) (*project, error) {
	var p project
	err := c.jsonWithContext(ctx, http.MethodGet, "/projects/"+name, nil, &p)
	if err == nil {
		if err := p.checkWorkspace(workspace); err != nil {
			return nil, fmt.Errorf("%w. Use --name to choose a different project", err)
		}
		fmt.Fprintf(out, "Using project %s in the %s workspace.\n", name, p.workspace())
		return &p, nil
	}
	var ae *apiError
	if !errors.As(err, &ae) || !ae.NotFound() {
		return nil, err
	}
	if workspace == "" {
		workspace, err = c.newWorkspace(ctx, name, in, out)
		if err != nil {
			return nil, err
		}
	}
	body := map[string]any{"name": name, "personal": workspace == personalWorkspace}
	if err := c.jsonWithContext(ctx, http.MethodPost, "/projects", body, &p); err != nil {
		return nil, err
	}
	if err := p.checkWorkspace(workspace); err != nil {
		return nil, fmt.Errorf("%w. Deployment stopped before uploading any code", err)
	}
	fmt.Fprintf(out, "Created project %s in the %s workspace.\n", name, p.workspace())
	return &p, nil
}

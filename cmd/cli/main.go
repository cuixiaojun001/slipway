package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"
)

type config struct {
	ServerURL string `json:"serverUrl"`
	Token     string `json:"token"`
}

type project struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Host        string `json:"host"`
	URL         string `json:"url"`
	Status      string `json:"status"`
	TLS         bool   `json:"tls"`
	HasDatabase bool   `json:"hasDatabase"`
	Personal    bool   `json:"personal"`
}

type deployment struct {
	ID        int64  `json:"id"`
	Status    string `json:"status"`
	Source    string `json:"source"`
	Image     string `json:"image"`
	Error     string `json:"error"`
	LogsURL   string `json:"logsUrl"`
	CreatedAt string `json:"createdAt"`
}

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

var rootCmd = &cobra.Command{
	Use:   "slipway",
	Short: "Put your app online from the command line",
	Long: `Slipway puts your app online: it builds your project folder on your own server and
gives it a web address. Sign in with ` + "`slipway login <server-url>`" + `, then run ` + "`slipway deploy`" + ` inside the project.`,
	// Errors are printed by main, which also knows the ones already explained on screen.
	SilenceUsage:  true,
	SilenceErrors: true,
}

var versionCmd = &cobra.Command{
	Use:     "version",
	Short:   "Print the version of the Slipway tool installed on this computer",
	Args:    cobra.NoArgs,
	Example: "  slipway version",
	Run:     func(cmd *cobra.Command, args []string) { fmt.Println("slipway " + version) },
}

func init() {
	rootCmd.AddCommand(versionCmd, loginCmd, deployCmd, statusCmd, logsCmd, dbCmd, envCmd, rollbackCmd, deleteCmd, mcpCmd)
}

func main() {
	if err := rootCmd.Execute(); err != nil {
		switch {
		case errors.Is(err, errInterrupted):
			os.Exit(130)
		case errors.Is(err, errReported):
			os.Exit(1)
		default:
			fmt.Fprintln(os.Stderr, "Error:", err)
			os.Exit(1)
		}
	}
}

func configPath() string {
	if p := os.Getenv("SLIPWAY_CONFIG"); p != "" {
		return p
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	return filepath.Join(dir, "slipway", "config.json")
}

func loadConfig() (config, error) {
	var cfg config
	b, err := os.ReadFile(configPath())
	if err != nil {
		return cfg, errors.New("not logged in yet. Run `slipway login <server-url>` to sign in")
	}
	if err := json.Unmarshal(b, &cfg); err != nil || cfg.ServerURL == "" || cfg.Token == "" {
		return cfg, fmt.Errorf("the saved login in %s is not valid; run `slipway login <server-url>` again", configPath())
	}
	return cfg, nil
}

func saveConfig(cfg config) error {
	path := configPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(cfg, "", "  ")
	return os.WriteFile(path, b, 0o600)
}

// apiError is a request the server rejected. msg is the server's explanation, or a
// description of the request when it gave none.
type apiError struct {
	status int
	msg    string
}

func (e *apiError) Error() string { return e.msg }

func (e *apiError) NotFound() bool { return e.status == http.StatusNotFound }

type client struct {
	base  string
	token string
	http  *http.Client
}

func newClient(cfg config) *client {
	return &client{base: strings.TrimRight(cfg.ServerURL, "/"), token: cfg.Token, http: &http.Client{}}
}

func (c *client) doWithContext(ctx context.Context, method, path, contentType string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(b, &e)
		msg := strings.TrimSpace(e.Error)
		if msg == "" {
			// A short plain-text body is worth showing; an HTML error page is not.
			msg = firstLine(string(b))
			if strings.HasPrefix(msg, "<") || len(msg) > 300 {
				msg = ""
			}
		}
		if msg == "" {
			msg = fmt.Sprintf("the server rejected %s %s with status %d", method, path, resp.StatusCode)
		}
		return nil, &apiError{status: resp.StatusCode, msg: msg}
	}
	return resp, nil
}

// firstLine keeps the start of a message, dropping any further lines and surrounding space.
func firstLine(s string) string {
	s, _, _ = strings.Cut(s, "\n")
	return strings.TrimSpace(s)
}

func (c *client) json(method, path string, in, out any) error {
	return c.jsonWithContext(context.Background(), method, path, in, out)
}

func (c *client) jsonWithContext(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	ct := ""
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body, ct = bytes.NewReader(b), "application/json"
	}
	resp, err := c.doWithContext(ctx, method, path, ct, body)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if out != nil {
		return json.NewDecoder(resp.Body).Decode(out)
	}
	io.Copy(io.Discard, resp.Body)
	return nil
}

// projectName resolves the project an argument refers to, defaulting to the current directory.
func projectName(args []string) string {
	if len(args) == 1 {
		return args[0]
	}
	if wd, err := os.Getwd(); err == nil {
		return sanitizeName(wd)
	}
	return "app"
}

func sanitizeName(dir string) string {
	base := filepath.Base(filepath.Clean(dir))
	var b strings.Builder
	for _, r := range strings.ToLower(base) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '-', r == '_', r == ' ', r == '.':
			b.WriteRune('-')
		}
	}
	name := strings.Trim(b.String(), "-")
	if len(name) > 40 {
		name = strings.Trim(name[:40], "-")
	}
	if name == "" {
		name = "app"
	}
	return name
}

var (
	tokenFlag string
	repoFlag  string
	nameFlag  string
	yesFlag   bool
	toFlag    int64
)

var loginCmd = &cobra.Command{
	Use:   "login <server-url> [--token <token>]",
	Short: "Sign in to a Slipway server",
	Long: `Sign in to a Slipway server.
Without --token this opens your browser to approve a short code; with --token it saves a personal token instead.`,
	Example: "  slipway login https://api.example.com\n  slipway login https://api.example.com --token <token>",
	Args:    cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		serverURL := strings.TrimRight(args[0], "/")
		if tokenFlag != "" {
			cfg := config{ServerURL: serverURL, Token: tokenFlag}
			probe := &client{base: serverURL, token: tokenFlag, http: &http.Client{Timeout: 15 * time.Second}}
			var projects []project
			if err := probe.json(http.MethodGet, "/projects", nil, &projects); err != nil {
				return fmt.Errorf("cannot reach %s with that token: %w", serverURL, err)
			}
			if err := saveConfig(cfg); err != nil {
				return err
			}
			fmt.Printf("Logged in to %s with a token.\n", serverURL)
			return nil
		}
		c := &client{base: serverURL, http: &http.Client{}}
		var start struct {
			DeviceCode      string `json:"deviceCode"`
			UserCode        string `json:"userCode"`
			VerificationURL string `json:"verificationUrl"`
			ExpiresIn       int    `json:"expiresIn"`
			Interval        int    `json:"interval"`
		}
		if err := c.json(http.MethodPost, "/auth/device/start", struct{}{}, &start); err != nil {
			ae := &apiError{}
			if errors.As(err, &ae) && ae.status == http.StatusNotImplemented {
				return fmt.Errorf("this server only accepts personal tokens; run `slipway login %s --token <token>`", serverURL)
			}
			return err
		}
		interval := time.Duration(max(start.Interval, 1)) * time.Second
		deadline := time.Now().Add(time.Duration(start.ExpiresIn) * time.Second)
		fmt.Printf("Open %s and enter the code: %s\n", start.VerificationURL, start.UserCode)
		fmt.Println("Waiting for approval…")
		for time.Now().Before(deadline) {
			var out struct {
				Token string `json:"token"`
				Email string `json:"email"`
			}
			err := c.json(http.MethodPost, "/auth/device/token", map[string]string{"deviceCode": start.DeviceCode}, &out)
			if err == nil {
				if err := saveConfig(config{ServerURL: serverURL, Token: out.Token}); err != nil {
					return err
				}
				fmt.Printf("Logged in to %s as %s.\n", serverURL, out.Email)
				return nil
			}
			ae := &apiError{}
			if !errors.As(err, &ae) || ae.status != http.StatusPreconditionRequired {
				return err
			}
			time.Sleep(interval)
		}
		return errors.New("login timed out; run `slipway login <server-url>` again")
	},
}

var statusCmd = &cobra.Command{
	Use:   "status [project]",
	Short: "Show your projects and whether they are online",
	Long: `Show your projects and whether they are online.
Each project is listed with its latest deployment status, web address and workspace. Pass a project name to show only that one.`,
	Example: "  slipway status\n  slipway status --workspace personal\n  slipway status my-app",
	Args:    cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		workspace, err := workspaceOption(cmd)
		if err != nil {
			return err
		}
		cfg, err := loadConfig()
		if err != nil {
			return err
		}
		c := newClient(cfg)
		if len(args) == 1 {
			var p project
			if err := c.json(http.MethodGet, "/projects/"+args[0], nil, &p); err != nil {
				return err
			}
			if err := p.checkWorkspace(workspace); err != nil {
				return err
			}
			printProjects(cmd.OutOrStdout(), []project{p})
			return nil
		}
		var ps []project
		if err := c.json(http.MethodGet, "/projects", nil, &ps); err != nil {
			return err
		}
		if workspace != "" {
			filtered := ps[:0]
			for _, p := range ps {
				if p.workspace() == workspace {
					filtered = append(filtered, p)
				}
			}
			if len(filtered) == 0 {
				fmt.Fprintf(cmd.OutOrStdout(), "No projects in the %s workspace.\n", workspace)
				return nil
			}
			ps = filtered
		}
		printProjects(cmd.OutOrStdout(), ps)
		return nil
	},
}

// printProjects writes the project table, or a friendly note when there is nothing to list.
func printProjects(w io.Writer, ps []project) {
	if len(ps) == 0 {
		fmt.Fprintln(w, "No projects yet. Run `slipway deploy` in a project folder to put your first app online.")
		return
	}
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "NAME\tSTATUS\tURL\tWORKSPACE")
	for _, p := range ps {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", p.Name, p.Status, p.URL, p.workspace())
	}
	tw.Flush()
}

var logsCmd = &cobra.Command{
	Use:   "logs <deployment-id>",
	Short: "Show the full build and deploy log of one deployment",
	Long: `Show the full build and deploy log of one deployment.
The deployment id is printed by ` + "`slipway deploy`" + ` when a deployment starts.`,
	Example: "  slipway logs 12",
	Args:    cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := loadConfig()
		if err != nil {
			return err
		}
		c := newClient(cfg)
		return streamLogs(cmd.Context(), c, "/deployments/"+args[0]+"/logs", func(line string) error {
			_, err := fmt.Fprintln(cmd.OutOrStdout(), line)
			return err
		})
	},
}

var dbCmd = &cobra.Command{
	Use:   "db",
	Short: "Manage the project's database",
	Long: `Manage the project's database.
Slipway can create an empty Postgres database that the app reaches through DATABASE_URL.`,
}

var dbCreateCmd = &cobra.Command{
	Use:   "create [project]",
	Short: "Create an empty Postgres database for the project",
	Long: `Create an empty Postgres database for the project.
The next deploy receives its address as DATABASE_URL, so the app can connect without any other setup.`,
	Example: "  slipway db create",
	Args:    cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := loadConfig()
		if err != nil {
			return err
		}
		name := projectName(args)
		var out struct {
			Kind     string `json:"kind"`
			Database string `json:"database"`
			User     string `json:"user"`
		}
		c := newClient(cfg)
		if err := c.json(http.MethodPost, "/projects/"+name+"/db", nil, &out); err != nil {
			return err
		}
		fmt.Printf("Created %s database %q for %s. DATABASE_URL is added on the next deploy.\n", out.Kind, out.Database, name)
		return nil
	},
}

var envCmd = &cobra.Command{
	Use:   "env",
	Short: "Manage the project's environment variables",
	Long: `Manage the project's environment variables.
Environment variables hold settings and secrets such as API keys; the app receives them every time it deploys.`,
}

var envListCmd = &cobra.Command{
	Use:     "list [project]",
	Short:   "List the project's environment variables",
	Example: "  slipway env list",
	Aliases: []string{"ls"},
	Args:    cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := loadConfig()
		if err != nil {
			return err
		}
		var vars []struct {
			Key    string `json:"key"`
			Source string `json:"source"`
			Value  string `json:"value"`
		}
		if err := newClient(cfg).json(http.MethodGet, "/projects/"+projectName(args)+"/env", nil, &vars); err != nil {
			return err
		}
		if len(vars) == 0 {
			fmt.Println("No environment variables set. Add one with `slipway env set KEY=VALUE`.")
			return nil
		}
		for _, v := range vars {
			if v.Source == "literal" {
				fmt.Printf("%s=%s\n", v.Key, v.Value)
				continue
			}
			fmt.Printf("%s  (injected from %s)\n", v.Key, v.Source)
		}
		return nil
	},
}

var envSetCmd = &cobra.Command{
	Use:   "set KEY=VALUE [project]",
	Short: "Set an environment variable for the project",
	Long: `Set an environment variable for the project.
The app receives the new value the next time you deploy.`,
	Example: "  slipway env set OPENAI_API_KEY=sk-...",
	Args:    cobra.RangeArgs(1, 2),
	RunE: func(cmd *cobra.Command, args []string) error {
		key, value, ok := strings.Cut(args[0], "=")
		if !ok || key == "" {
			return fmt.Errorf("expected KEY=VALUE, got %q", args[0])
		}
		cfg, err := loadConfig()
		if err != nil {
			return err
		}
		name := projectName(args[1:])
		if err := newClient(cfg).json(http.MethodPut, "/projects/"+name+"/env/"+key, map[string]string{"value": value}, nil); err != nil {
			return err
		}
		fmt.Printf("Set %s for %s. Deploy again to apply it.\n", key, name)
		return nil
	},
}

var envUnsetCmd = &cobra.Command{
	Use:   "unset KEY [project]",
	Short: "Remove an environment variable from the project",
	Long: `Remove an environment variable from the project.
The app no longer receives it after the next deploy.`,
	Example: "  slipway env unset OPENAI_API_KEY",
	Args:    cobra.RangeArgs(1, 2),
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := loadConfig()
		if err != nil {
			return err
		}
		name := projectName(args[1:])
		if err := newClient(cfg).json(http.MethodDelete, "/projects/"+name+"/env/"+args[0], nil, nil); err != nil {
			return err
		}
		fmt.Printf("Removed %s for %s. Deploy again to apply it.\n", args[0], name)
		return nil
	},
}

var rollbackCmd = &cobra.Command{
	Use:   "rollback [project] [--to deployment-id]",
	Short: "Put an earlier build of the project back online",
	Long: `Put an earlier build of the project back online.
By default the previous successful build is used; pass --to to choose a specific deployment.`,
	Example: "  slipway rollback\n  slipway rollback my-app --to 12",
	Args:    cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := loadConfig()
		if err != nil {
			return err
		}
		c := newClient(cfg)
		ctx, stop := interruptContext()
		defer stop()
		name := projectName(args)
		var p project
		if err := c.json(http.MethodGet, "/projects/"+name, nil, &p); err != nil {
			return err
		}
		body := map[string]any{}
		if toFlag != 0 {
			body["toDeploymentId"] = toFlag
		}
		var d deployment
		if err := c.json(http.MethodPost, "/projects/"+name+"/rollback", body, &d); err != nil {
			return err
		}
		disp := newDeployDisplay(cmd.OutOrStdout(), d.ID)
		disp.announce(fmt.Sprintf("Rolling back %s…", name))
		return followDeployment(ctx, c, &p, d, disp)
	},
}

var deleteCmd = &cobra.Command{
	Use:     "delete <project>",
	Short:   "Delete a project and everything that belongs to it",
	Long:    `Delete a project and everything that belongs to it.\nThe app, its deployment history and its database are removed for good.`,
	Example: "  slipway delete my-app",
	Aliases: []string{"rm"},
	Args:    cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := loadConfig()
		if err != nil {
			return err
		}
		name := args[0]
		if !yesFlag {
			fmt.Printf("Delete project %q including its deployment history and database? Type the project name to confirm: ", name)
			var answer string
			if _, err := fmt.Scanln(&answer); err != nil || answer != name {
				return errors.New("aborted")
			}
		}
		if err := newClient(cfg).json(http.MethodDelete, "/projects/"+name+"?confirm=true", nil, nil); err != nil {
			return err
		}
		fmt.Printf("Deleted %s.\n", name)
		return nil
	},
}

func init() {
	dbCmd.AddCommand(dbCreateCmd)
	envCmd.AddCommand(envListCmd, envSetCmd, envUnsetCmd)
	loginCmd.Flags().StringVar(&tokenFlag, "token", "", "API token printed by the installer")
	deleteCmd.Flags().BoolVar(&yesFlag, "yes", false, "skip the confirmation prompt")
	rollbackCmd.Flags().Int64Var(&toFlag, "to", 0, "deployment id to roll back to")
}

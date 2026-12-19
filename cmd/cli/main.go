package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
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
	Use:          "slipway",
	Short:        "Ship AI-coded apps from the command line",
	SilenceUsage: true,
}

var versionCmd = &cobra.Command{
	Use:   "version",
	Short: "Print the CLI version",
	Run:   func(cmd *cobra.Command, args []string) { fmt.Println("slipway " + version) },
}

func init() {
	rootCmd.AddCommand(versionCmd, loginCmd, deployCmd, statusCmd, logsCmd, dbCmd, envCmd, rollbackCmd, deleteCmd, mcpCmd)
}

func main() {
	if err := rootCmd.Execute(); err != nil {
		os.Exit(1)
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
		return cfg, errors.New("not logged in; run: slipway login <server-url> --token <token>")
	}
	if err := json.Unmarshal(b, &cfg); err != nil || cfg.ServerURL == "" || cfg.Token == "" {
		return cfg, fmt.Errorf("invalid config %s; run slipway login again", configPath())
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

func (c *client) do(method, path, contentType string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequest(method, c.base+path, body)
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
		msg := e.Error
		if msg == "" {
			msg = strings.TrimSpace(string(b))
		}
		return nil, &apiError{status: resp.StatusCode, msg: fmt.Sprintf("%s %s: %s (%d)", method, path, msg, resp.StatusCode)}
	}
	return resp, nil
}

func (c *client) json(method, path string, in, out any) error {
	var body io.Reader
	ct := ""
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body, ct = bytes.NewReader(b), "application/json"
	}
	resp, err := c.do(method, path, ct, body)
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

func (c *client) ensureProject(name string) (*project, error) {
	var p project
	err := c.json(http.MethodGet, "/projects/"+name, nil, &p)
	if err == nil {
		return &p, nil
	}
	var ae *apiError
	if errors.As(err, &ae) && ae.NotFound() {
		if err := c.json(http.MethodPost, "/projects", map[string]string{"name": name}, &p); err != nil {
			return nil, err
		}
		fmt.Printf("created project %s\n", name)
		return &p, nil
	}
	return nil, err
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

// followDeployment streams a deployment's log until it ends and reports the outcome.
func followDeployment(c *client, p *project, d deployment) error {
	if err := streamLogs(c, d.LogsURL); err != nil {
		return err
	}
	if err := c.json(http.MethodGet, fmt.Sprintf("/deployments/%d", d.ID), nil, &d); err != nil {
		return err
	}
	if d.Status != "running" {
		return fmt.Errorf("deployment %d %s: %s", d.ID, d.Status, d.Error)
	}
	fmt.Printf("\nlive at %s\n", p.URL)
	return nil
}

func streamLogs(c *client, path string) error {
	resp, err := c.do(http.MethodGet, path, "", nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	buf := make([]byte, 64*1024)
	var line []byte
	read := func() ([]byte, error) {
		for {
			n, err := resp.Body.Read(buf)
			line = append(line, buf[:n]...)
			if i := bytes.IndexByte(line, '\n'); i >= 0 {
				out := append([]byte(nil), line[:i]...)
				line = line[i+1:]
				return out, nil
			}
			if err != nil {
				return nil, err
			}
		}
	}
	for {
		raw, err := read()
		if err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
		s := strings.TrimRight(string(raw), "\r")
		switch {
		case s == "event: end":
			return nil
		case strings.HasPrefix(s, "data: "):
			fmt.Println(strings.TrimPrefix(s, "data: "))
		}
	}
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
	Short: "Sign in with your Slipway account (opens the dashboard) or a personal token",
	Args:  cobra.ExactArgs(1),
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
			fmt.Printf("logged in to %s with a token\n", serverURL)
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
				return fmt.Errorf("%s uses token authentication: run slipway login %s --token <token>", serverURL, serverURL)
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
				fmt.Printf("Logged in to %s as %s\n", serverURL, out.Email)
				return nil
			}
			ae := &apiError{}
			if !errors.As(err, &ae) || ae.status != http.StatusPreconditionRequired {
				return err
			}
			time.Sleep(interval)
		}
		return errors.New("login timed out; run slipway login again")
	},
}

var statusCmd = &cobra.Command{
	Use:   "status [project]",
	Short: "Show projects and their latest deployment status",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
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
			fmt.Printf("%s\t%s\t%s\n", p.Name, p.Status, p.URL)
			return nil
		}
		var ps []project
		if err := c.json(http.MethodGet, "/projects", nil, &ps); err != nil {
			return err
		}
		if len(ps) == 0 {
			fmt.Println("no projects yet; run `slipway deploy` in a project directory")
			return nil
		}
		fmt.Println("NAME\tSTATUS\tURL")
		for _, p := range ps {
			fmt.Printf("%s\t%s\t%s\n", p.Name, p.Status, p.URL)
		}
		return nil
	},
}

var logsCmd = &cobra.Command{
	Use:   "logs <deployment-id>",
	Short: "Replay the build and deploy log of a deployment",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := loadConfig()
		if err != nil {
			return err
		}
		return streamLogs(newClient(cfg), "/deployments/"+args[0]+"/logs")
	},
}

var dbCmd = &cobra.Command{
	Use:   "db",
	Short: "Manage the project database",
}

var dbCreateCmd = &cobra.Command{
	Use:   "create [project]",
	Short: "Create the project's Postgres database and inject DATABASE_URL on the next deploy",
	Args:  cobra.MaximumNArgs(1),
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
		fmt.Printf("%s database %q created for %s; DATABASE_URL is injected on the next deploy\n", out.Kind, out.Database, name)
		return nil
	},
}

var envCmd = &cobra.Command{
	Use:   "env",
	Short: "Manage environment variables; they are injected on the next deploy",
}

var envListCmd = &cobra.Command{
	Use:   "list [project]",
	Short: "List the project's environment variables",
	Args:  cobra.MaximumNArgs(1),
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
			fmt.Println("no environment variables")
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
	Short: "Set an environment variable, e.g. OPENAI_API_KEY=sk-...",
	Args:  cobra.RangeArgs(1, 2),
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
		fmt.Printf("set %s for %s; redeploy to apply\n", key, name)
		return nil
	},
}

var envUnsetCmd = &cobra.Command{
	Use:   "unset KEY [project]",
	Short: "Remove an environment variable",
	Args:  cobra.RangeArgs(1, 2),
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := loadConfig()
		if err != nil {
			return err
		}
		name := projectName(args[1:])
		if err := newClient(cfg).json(http.MethodDelete, "/projects/"+name+"/env/"+args[0], nil, nil); err != nil {
			return err
		}
		fmt.Printf("removed %s for %s; redeploy to apply\n", args[0], name)
		return nil
	},
}

var rollbackCmd = &cobra.Command{
	Use:   "rollback [project] [--to deployment-id]",
	Short: "Redeploy an earlier build; defaults to the previous running one",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := loadConfig()
		if err != nil {
			return err
		}
		c := newClient(cfg)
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
		fmt.Printf("rolling back %s (deployment %d)\n", name, d.ID)
		return followDeployment(c, &p, d)
	},
}

var deleteCmd = &cobra.Command{
	Use:   "delete <project>",
	Short: "Delete a project, its workload and its database",
	Args:  cobra.ExactArgs(1),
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
		fmt.Printf("deleted %s\n", name)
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

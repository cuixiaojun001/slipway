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
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Host   string `json:"host"`
	Status string `json:"status"`
}

type deployment struct {
	ID        int64  `json:"id"`
	Status    string `json:"status"`
	Source    string `json:"source"`
	Error     string `json:"error"`
	LogsURL   string `json:"logsUrl"`
	CreatedAt string `json:"createdAt"`
}

var rootCmd = &cobra.Command{
	Use:          "slipway",
	Short:        "Ship AI-coded apps from the command line",
	SilenceUsage: true,
}

func init() {
	rootCmd.AddCommand(loginCmd, deployCmd, statusCmd, logsCmd, dbCmd)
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
	return &client{base: strings.TrimRight(cfg.ServerURL, "/"), token: cfg.Token, http: &http.Client{Timeout: 0}}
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
)

var loginCmd = &cobra.Command{
	Use:   "login <server-url> --token <token>",
	Short: "Save the server address and token printed by the installer",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if tokenFlag == "" {
			return errors.New("--token is required")
		}
		cfg := config{ServerURL: args[0], Token: tokenFlag}
		c := newClient(cfg)
		var projects []project
		probe := &client{base: c.base, token: c.token, http: &http.Client{Timeout: 15 * time.Second}}
		if err := probe.json(http.MethodGet, "/projects", nil, &projects); err != nil {
			return fmt.Errorf("cannot reach %s: %w", cfg.ServerURL, err)
		}
		if err := saveConfig(cfg); err != nil {
			return err
		}
		fmt.Printf("logged in to %s\n", cfg.ServerURL)
		return nil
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
			fmt.Printf("%s\t%s\thttp://%s\n", p.Name, p.Status, p.Host)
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
			fmt.Printf("%s\t%s\thttp://%s\n", p.Name, p.Status, p.Host)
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
		name := ""
		if len(args) == 1 {
			name = args[0]
		} else if wd, err := os.Getwd(); err == nil {
			name = sanitizeName(wd)
		} else {
			name = sanitizeName(".")
		}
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

func init() {
	dbCmd.AddCommand(dbCreateCmd)
	loginCmd.Flags().StringVar(&tokenFlag, "token", "", "API token printed by the installer")
}

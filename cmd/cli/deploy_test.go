package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func TestDeployNameFromSource(t *testing.T) {
	parent := filepath.Join(t.TempDir(), "outside")
	dir := filepath.Join(parent, "Hello_World")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(parent)
	for _, tc := range []struct {
		src  deployInput
		want string
	}{
		{deployInput{Path: "."}, "outside"},
		{deployInput{Path: "./Hello_World/"}, "hello-world"},
		{deployInput{Path: dir}, "hello-world"},
		{deployInput{Path: "Hello_World/.."}, "outside"},
		{deployInput{Path: dir, Name: "custom"}, "custom"},
		{deployInput{Repo: "https://github.com/org/Hello_World.git/"}, "hello-world"},
		{deployInput{Repo: "https://git.example.org/org/repo.git", Name: "override"}, "override"},
	} {
		src := tc.src
		if err := src.resolve(); err != nil || src.Name != tc.want {
			t.Errorf("resolve %+v: name %q, want %q, err %v", tc.src, src.Name, tc.want, err)
		}
	}
	for _, src := range []deployInput{
		{Path: "missing"}, {Path: dir, Name: "bad/name"},
		{Path: dir, Repo: "https://example.org/abc"}, {Repo: "https://example.org/"},
	} {
		if err := src.resolve(); err == nil {
			t.Errorf("accepted invalid source %+v", src)
		}
	}
}

func TestCreateInWorkspace(t *testing.T) {
	const account = `{"user":{"email":"dev@example.test"}}`
	for _, tc := range []struct {
		name, workspace, auth, input, want string
	}{
		{"explicit personal", "personal", "", "", "personal"},
		{"explicit team", "team", "", "", "team"},
		{"account script", "", account, "", "personal"},
		{"automation", "", `{"user":{"email":"automation"}}`, "", "team"},
		{"no accounts", "", `{"user":null}`, "", "team"},
		{"interactive default", "", account, "\n", "personal"},
		{"interactive team", "", account, "wrong\n2\n", "team"},
		{"interactive cancel", "", account, "wrong\n", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mux := http.NewServeMux()
			mux.HandleFunc("GET /auth/status", func(w http.ResponseWriter, r *http.Request) {
				if tc.auth == "" {
					t.Error("unexpected account lookup for explicit workspace")
				}
				fmt.Fprint(w, tc.auth)
			})
			mux.HandleFunc("POST /projects", func(w http.ResponseWriter, r *http.Request) {
				var body struct {
					Name     string `json:"name"`
					Personal *bool  `json:"personal"`
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Name != "hello" ||
					tc.want == "" || body.Personal == nil || *body.Personal != (tc.want == "personal") {
					t.Errorf("unexpected project creation: %+v, err %v", body, err)
				}
				json.NewEncoder(w).Encode(body)
			})
			srv := httptest.NewServer(mux)
			defer srv.Close()
			c := newClient(config{ServerURL: srv.URL})
			var in io.Reader
			if tc.input != "" {
				in = strings.NewReader(tc.input)
			}
			var out bytes.Buffer
			p, err := c.ensureProject(t.Context(), "hello", tc.workspace, in, &out)
			if tc.want == "" {
				if err == nil || !strings.Contains(err.Error(), "cancelled") {
					t.Fatalf("expected cancelled selection, got %v", err)
				}
				return
			}
			if err != nil || p.workspace() != tc.want || !strings.Contains(out.String(), tc.want+" workspace") {
				t.Fatalf("project %v, output %q, err %v", p, out.String(), err)
			}
		})
	}
}

func TestDeployDoesNotUploadAcrossWorkspaces(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir("hello-world", 0o755); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/projects/hello-world" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
			http.Error(w, "unexpected", 400)
			return
		}
		fmt.Fprint(w, `{"name":"hello-world","personal":false}`)
	}))
	defer srv.Close()
	t.Setenv("SLIPWAY_CONFIG", filepath.Join(t.TempDir(), "config.json"))
	cfg := config{ServerURL: srv.URL, Token: "test"}
	if err := saveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	cmd := &cobra.Command{Use: "deploy", RunE: runDeploy, SilenceUsage: true, SilenceErrors: true}
	cmd.Flags().String("workspace", "", "")
	cmd.SetArgs([]string{"hello-world", "--workspace", "personal"})
	if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "team workspace") {
		t.Fatalf("expected a workspace mismatch, got %v", err)
	}
	p, err := newClient(cfg).ensureProject(t.Context(), "hello-world", "", strings.NewReader("1\n"), io.Discard)
	if err != nil || p.workspace() != "team" {
		t.Fatalf("existing project must retain its workspace: %v, %v", p, err)
	}
}

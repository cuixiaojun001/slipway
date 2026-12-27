package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestPrintProjectsAlignsColumns(t *testing.T) {
	var out bytes.Buffer
	printProjects(&out, []project{
		{Name: "my-app", Status: "running", URL: "http://my-app.example.com", Personal: true},
		{Name: "blog", Status: "failed", URL: "http://blog.example.com"},
	})
	want := "NAME    STATUS   URL                        WORKSPACE\n" +
		"my-app  running  http://my-app.example.com  personal\n" +
		"blog    failed   http://blog.example.com    team\n"
	if got := out.String(); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestPrintProjectsEmptyState(t *testing.T) {
	var out bytes.Buffer
	printProjects(&out, nil)
	if got := out.String(); got != "No projects yet. Run `slipway deploy` in a project folder to put your first app online.\n" {
		t.Errorf("got %q", got)
	}
}

func TestAPIErrorPrefersTheServerExplanation(t *testing.T) {
	cases := []struct {
		name    string
		body    string
		wantMsg string
	}{
		{"json error", `{"error":"project \"blog\" not found"}`, `project "blog" not found`},
		{"plain text", "upload rejected: too large\nmore detail", "upload rejected: too large"},
		{"html page", "<html>\n<body>502 Bad Gateway</body>\n</html>", "the server rejected GET /projects with status 502"},
		{"empty body", "", "the server rejected GET /projects with status 502"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status := http.StatusBadGateway
			if tc.name == "json error" {
				status = http.StatusNotFound
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(status)
				fmt.Fprint(w, tc.body)
			}))
			t.Cleanup(srv.Close)

			_, err := (&client{base: srv.URL, http: srv.Client()}).doWithContext(context.Background(), http.MethodGet, "/projects", "", nil)
			var ae *apiError
			if !errors.As(err, &ae) {
				t.Fatalf("err = %v, want an apiError", err)
			}
			if ae.Error() != tc.wantMsg || ae.status != status {
				t.Errorf("got %q (status %d), want %q (status %d)", ae.Error(), ae.status, tc.wantMsg, status)
			}
		})
	}
}

func TestLoginWithToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/projects" || r.Header.Get("Authorization") != "Bearer secret" {
			http.Error(w, fmt.Sprintf("unexpected %s %q", r.URL.Path, r.Header.Get("Authorization")), http.StatusInternalServerError)
			return
		}
		fmt.Fprint(w, "[]")
	}))
	t.Cleanup(srv.Close)
	t.Setenv("SLIPWAY_CONFIG", filepath.Join(t.TempDir(), "config.json"))
	tokenFlag = "secret"
	t.Cleanup(func() { tokenFlag = "" })

	if err := loginCmd.RunE(loginCmd, []string{srv.URL + "/"}); err != nil {
		t.Fatalf("login --token: %v", err)
	}
	cfg, err := loadConfig()
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}
	if cfg.Token != "secret" || cfg.ServerURL != srv.URL {
		t.Errorf("saved %+v, want token secret and server %s", cfg, srv.URL)
	}
}

func TestLoginWithDeviceCode(t *testing.T) {
	polls := 0
	mux := http.NewServeMux()
	mux.HandleFunc("POST /auth/device/start", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"deviceCode":"dev-1","userCode":"ABCD-EFGH","verificationUrl":"http://example.com/device","expiresIn":60,"interval":1}`)
	})
	mux.HandleFunc("POST /auth/device/token", func(w http.ResponseWriter, r *http.Request) {
		polls++
		if polls == 1 {
			w.WriteHeader(http.StatusPreconditionRequired)
			fmt.Fprint(w, `{"error":"authorization pending"}`)
			return
		}
		fmt.Fprint(w, `{"token":"tok","email":"me@example.com"}`)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	t.Setenv("SLIPWAY_CONFIG", filepath.Join(t.TempDir(), "config.json"))
	tokenFlag = ""

	if err := loginCmd.RunE(loginCmd, []string{srv.URL}); err != nil {
		t.Fatalf("login: %v", err)
	}
	if polls != 2 {
		t.Errorf("polled %d times, want 2", polls)
	}
	b, err := os.ReadFile(configPath())
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	if want := "\"token\": \"tok\""; !bytes.Contains(b, []byte(want)) {
		t.Errorf("config %s lacks %s", b, want)
	}
}

func TestLoginExplainsTokenOnlyServers(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /auth/device/start", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotImplemented)
		fmt.Fprint(w, `{"error":"device login is not configured"}`)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	err := loginCmd.RunE(loginCmd, []string{srv.URL})
	if err == nil || !bytes.Contains([]byte(err.Error()), []byte("--token")) {
		t.Errorf("err = %v, want advice to use --token", err)
	}
}

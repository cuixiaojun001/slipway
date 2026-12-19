package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestReadSSE(t *testing.T) {
	body := "data: first\n\ndata: second\r\nignored\nevent: end\ndata: never\n\n"
	var got []string
	err := readSSE(strings.NewReader(body), func(line string) error {
		got = append(got, line)
		return nil
	})
	if err != nil {
		t.Fatalf("readSSE: %v", err)
	}
	if want := "first,second"; strings.Join(got, ",") != want {
		t.Errorf("got %q, want %q", strings.Join(got, ","), want)
	}
}

func TestReadSSEStopsAtClosedBody(t *testing.T) {
	var got []string
	err := readSSE(strings.NewReader("data: a\ndata: b"), func(line string) error {
		got = append(got, line)
		return nil
	})
	if err != nil {
		t.Fatalf("readSSE: %v", err)
	}
	if strings.Join(got, ",") != "a,b" {
		t.Errorf("got %q, want a,b", strings.Join(got, ","))
	}
}

func TestReadSSEStopsWhenConsumerFails(t *testing.T) {
	stop := errors.New("stop")
	calls := 0
	err := readSSE(strings.NewReader("data: a\ndata: b\n"), func(line string) error {
		calls++
		return stop
	})
	if !errors.Is(err, stop) || calls != 1 {
		t.Errorf("err = %v after %d calls, want %v after 1", err, calls, stop)
	}
}

// fakeDeploymentServer answers the two requests followDeployment makes: the SSE log
// and the final deployment status.
func fakeDeploymentServer(t *testing.T, log []string, status, errSummary string) *client {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /deployments/12/logs", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for _, line := range log {
			fmt.Fprintf(w, "data: %s\n\n", line)
		}
		fmt.Fprint(w, "event: end\ndata: \n\n")
	})
	mux.HandleFunc("GET /deployments/12", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"id":12,"status":%q,"error":%q,"logsUrl":"/deployments/12/logs"}`, status, errSummary)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return &client{base: srv.URL, http: srv.Client()}
}

var liveLog = []string{
	"detected next on port 3000",
	"building registry.local/slipway/prj-3:d12",
	"#1 [internal] load build definition from Dockerfile",
	"#1 DONE 0.1s",
	"pushed registry.local/slipway/prj-3:d12",
	"rolling out in namespace prj-3",
	"application status: running",
	"live at http://my-app.example.com",
}

func TestFollowDeploymentPrintsOneLinePerPhase(t *testing.T) {
	c := fakeDeploymentServer(t, liveLog, "running", "")
	var out bytes.Buffer
	disp := newDeployDisplay(&out, 12)
	disp.announce("Uploading my-app…")
	p := &project{URL: "http://my-app.example.com"}
	d := deployment{ID: 12, LogsURL: "/deployments/12/logs"}
	if err := followDeployment(context.Background(), c, p, d, disp); err != nil {
		t.Fatalf("followDeployment: %v", err)
	}
	want := `Uploading my-app…
  detected next on port 3000
Building… (deployment 12)
  #1 [internal] load build definition from Dockerfile
  #1 DONE 0.1s
  pushed registry.local/slipway/prj-3:d12
Deploying…
  application status: running

live at http://my-app.example.com
`
	if got := out.String(); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

var npmFailureLog = []string{
	"detected next on port 3000",
	"building registry.local/slipway/prj-3:d12",
	"#10 1.2 npm ERR! Exit status 1",
	"#10 ERROR: process \"/bin/sh -c npm run build\" did not complete successfully: exit code: 1",
	"failed: build: failed to solve: process \"/bin/sh -c npm run build\" did not complete successfully: exit code: 1",
}

func TestFollowDeploymentSummarisesFailure(t *testing.T) {
	c := fakeDeploymentServer(t, npmFailureLog, "failed", "build: failed to solve: process \"/bin/sh -c npm run build\" did not complete successfully: exit code: 1")
	var out bytes.Buffer
	disp := newDeployDisplay(&out, 12)
	disp.announce("Uploading my-app…")
	err := followDeployment(context.Background(), c, &project{URL: "http://my-app.example.com"}, deployment{ID: 12, LogsURL: "/deployments/12/logs"}, disp)
	if !errors.Is(err, errReported) {
		t.Fatalf("err = %v, want errReported", err)
	}
	got := out.String()
	want := `Uploading my-app…
  detected next on port 3000
Building… (deployment 12)
  #10 1.2 npm ERR! Exit status 1
  #10 ERROR: process "/bin/sh -c npm run build" did not complete successfully: exit code: 1
  failed: build: failed to solve: process "/bin/sh -c npm run build" did not complete successfully: exit code: 1

Deployment 12 failed.
  detected next on port 3000
  #10 1.2 npm ERR! Exit status 1
  #10 ERROR: process "/bin/sh -c npm run build" did not complete successfully: exit code: 1
  failed: build: failed to solve: process "/bin/sh -c npm run build" did not complete successfully: exit code: 1

` + hintBuild + `
The full log is available with ` + "`slipway logs 12`" + `.
`
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestFollowDeploymentInterrupted(t *testing.T) {
	c := fakeDeploymentServer(t, liveLog, "running", "")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var out bytes.Buffer
	disp := newDeployDisplay(&out, 12)
	disp.announce("Uploading my-app…")
	err := followDeployment(ctx, c, &project{URL: "http://my-app.example.com"}, deployment{ID: 12, LogsURL: "/deployments/12/logs"}, disp)
	if !errors.Is(err, errInterrupted) {
		t.Fatalf("err = %v, want errInterrupted", err)
	}
	got := out.String()
	for _, want := range []string{"deployment 12 continues on the server", "`slipway status`", "`slipway logs 12`"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "Error") {
		t.Errorf("an interrupt is not an error:\n%s", got)
	}
}

func TestFollowDeploymentLostConnection(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /deployments/12/logs", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: building image\n\n")
		panic(http.ErrAbortHandler)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	var out bytes.Buffer
	disp := newDeployDisplay(&out, 12)
	disp.announce("Uploading my-app…")
	err := followDeployment(context.Background(), &client{base: srv.URL, http: srv.Client()}, &project{}, deployment{ID: 12, LogsURL: "/deployments/12/logs"}, disp)
	if !errors.Is(err, errReported) {
		t.Fatalf("err = %v, want errReported", err)
	}
	if got := out.String(); !strings.Contains(got, "Lost the connection to the server; deployment 12 keeps running there.") {
		t.Errorf("missing the connection-lost note in:\n%s", got)
	}
}

package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/cuixiaojun001/slipway/internal/store"
)

type logDeployer struct {
	*fakeDeployer
	read func(int64, string) (RuntimeLogs, error)
}

func (d logDeployer) RuntimeLogs(_ context.Context, id int64, pod string) (RuntimeLogs, error) {
	return d.read(id, pod)
}

func TestRuntimeLogs(t *testing.T) {
	h := newHarness(t, &fakeDeployer{})
	h.createProject("api")
	project, err := h.store.GetProject(t.Context(), "api")
	if err != nil {
		t.Fatal(err)
	}
	const path = "/projects/api/runtime-logs?pod=main-1"
	if rec := h.do("GET", path, "", false); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous request: %d", rec.Code)
	}
	if rec := h.do("GET", path, "", true); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("unsupported deployer: %d", rec.Code)
	}

	h.srv.deployer = logDeployer{h.deployer, func(id int64, pod string) (RuntimeLogs, error) {
		if id != project.ID || pod != "main-1" {
			t.Fatalf("unexpected request for project %d, pod %q", id, pod)
		}
		return RuntimeLogs{Pods: []string{pod}, Pod: pod, Text: "listening\n"}, nil
	}}
	rec := h.do("GET", path, "", true)
	var got RuntimeLogs
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-store" ||
		json.Unmarshal(rec.Body.Bytes(), &got) != nil || got.Text != "listening\n" || got.Pod != "main-1" {
		t.Fatalf("response: %d %s", rec.Code, rec.Body)
	}
	h.srv.deployer = logDeployer{h.deployer, func(int64, string) (RuntimeLogs, error) {
		return RuntimeLogs{}, errors.New("internal cluster details")
	}}
	rec = h.do("GET", path, "", true)
	if rec.Code != http.StatusBadGateway || strings.Contains(rec.Body.String(), "internal cluster details") {
		t.Fatalf("upstream failure: %d %s", rec.Code, rec.Body)
	}
}

func TestLogAccessRequiresProjectMembership(t *testing.T) {
	h := newAccountHarness(t, &fakeDeployer{})
	h.createProject("private-app")
	ctx := t.Context()
	project, err := h.store.GetProject(ctx, "private-app")
	if err != nil {
		t.Fatal(err)
	}
	d, err := h.store.CreateDeployment(ctx, project.ID, store.SourceTarball, "", "static", 80)
	if err != nil {
		t.Fatal(err)
	}
	buf := h.srv.logBuffer(d.ID)
	buf.Printf("build output")
	buf.Close()
	h.srv.deployer = logDeployer{h.deployer, func(int64, string) (RuntimeLogs, error) {
		return RuntimeLogs{Text: "server output"}, nil
	}}
	const email = "viewer@example.com"
	if err := h.store.UpsertUser(ctx, email, store.RoleMember); err != nil {
		t.Fatal(err)
	}
	member := sessionCookie(t, h, email)
	deployment := fmt.Sprintf("/deployments/%d", d.ID)
	check := func(want int) {
		t.Helper()
		for _, path := range []string{deployment, deployment + "/logs", "/projects/private-app/runtime-logs"} {
			if rec := doWithCookie(h, "GET", path, "", member); rec.Code != want {
				t.Fatalf("GET %s = %d, want %d", path, rec.Code, want)
			}
		}
	}
	check(http.StatusNotFound)
	if err := h.store.AddProjectMember(ctx, project.ID, email, ProjectRoleMember); err != nil {
		t.Fatal(err)
	}
	check(http.StatusOK)
}

func TestDeploymentLogsAfterRestart(t *testing.T) {
	h := newHarness(t, &fakeDeployer{})
	ctx := t.Context()
	project, err := h.store.CreateProject(ctx, "site")
	if err != nil {
		t.Fatal(err)
	}
	for _, status := range []string{store.StatusRunning, store.StatusFailed} {
		d, err := h.store.CreateDeployment(ctx, project.ID, store.SourceTarball, "", "static", 80)
		if err != nil {
			t.Fatal(err)
		}
		if err := h.store.SetDeploymentStatus(ctx, d.ID, status, ""); err != nil {
			t.Fatal(err)
		}
		timeout, cancel := context.WithTimeout(ctx, time.Second)
		req := httptest.NewRequestWithContext(timeout, "GET", fmt.Sprintf("/deployments/%d/logs", d.ID), nil)
		req.Header.Set("Authorization", "Bearer secret")
		rec := httptest.NewRecorder()
		h.handler.ServeHTTP(rec, req)
		cancel()
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "event: end") {
			t.Fatalf("missing end after restart: %d %s", rec.Code, rec.Body)
		}
	}
}

func TestLongLogReplay(t *testing.T) {
	logs := NewLogBuffer()
	for i := range 2048 {
		logs.Printf("line %d", i)
	}
	done := make(chan int, 1)
	go func() {
		lines, cancel := logs.Subscribe()
		defer cancel()
		logs.Printf("live")
		logs.Close()
		count := 0
		for range lines {
			count++
		}
		done <- count
	}()
	select {
	case n := <-done:
		if n != 2049 {
			t.Fatalf("replayed %d lines", n)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("replay blocked")
	}
}

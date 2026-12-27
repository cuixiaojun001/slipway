package api

import (
	"context"
	"log/slog"
	"net/http"
	"time"
)

// RuntimeLogs is a bounded snapshot of one replica and its available peers.
type RuntimeLogs struct {
	Pods []string `json:"pods"`
	Pod  string   `json:"pod"`
	Text string   `json:"text"`
}

type runtimeLogReader interface {
	RuntimeLogs(context.Context, int64, string) (RuntimeLogs, error)
}

func (s *Server) handleRuntimeLogs(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	project, ok := s.lookupProject(w, r)
	if !ok {
		return
	}
	reader, ok := s.deployer.(runtimeLogReader)
	if !ok {
		writeErr(w, http.StatusServiceUnavailable, "Runtime logs are not configured.")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	logs, err := reader.RuntimeLogs(ctx, project.ID, r.URL.Query().Get("pod"))
	if err != nil {
		if r.Context().Err() == nil {
			slog.Warn("read runtime logs", "project", project.Name, "err", err)
			writeErr(w, http.StatusBadGateway, "Could not read runtime logs.")
		}
		return
	}
	writeJSON(w, http.StatusOK, logs)
}

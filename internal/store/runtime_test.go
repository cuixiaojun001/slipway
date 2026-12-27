package store

import (
	"errors"
	"slices"
	"testing"
)

func TestRuntimeSnapshotsAndDomainClaims(t *testing.T) {
	ctx := t.Context()
	s := newTestStore(t)
	a, err := s.CreateProject(ctx, "app-a")
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.CreateProject(ctx, "app-b")
	if err != nil {
		t.Fatal(err)
	}
	read := func(id int64) RuntimeState {
		t.Helper()
		state, err := s.Runtime(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return state
	}
	save := func(id int64, state RuntimeState, want error) {
		t.Helper()
		if err := s.SaveRuntime(ctx, id, state); !errors.Is(err, want) {
			t.Fatalf("SaveRuntime=%v, want %v", err, want)
		}
	}
	first := read(a.ID)
	if first.Revision != 0 || first.Draft.Replicas != 1 || len(first.Changes()) != 0 {
		t.Fatalf("unexpected defaults: %+v", first)
	}
	first.Draft.Domains = []string{"demo.test"}
	first.Draft.CPU = 250
	first.Draft.Secrets = []RuntimeSecret{{Name: "auth", Ref: "ref1", Keys: []string{"cert"}}}
	save(a.ID, first, nil)
	save(a.ID, first, ErrRuntimeConflict)
	pending, err := s.PendingRuntime(ctx, a.ID)
	if err != nil || !slices.Equal(pending, []string{"Domain demo.test", "Secret auth", "cpu"}) {
		t.Fatalf("pending=%v, %v", pending, err)
	}
	other := read(b.ID)
	other.Draft.Domains = []string{"DEMO.test"}
	save(b.ID, other, ErrDomainTaken)
	if read(b.ID).Revision != 0 {
		t.Fatal("rejected transaction changed another project")
	}
	state := read(a.ID)
	state.Applied = state.Draft
	save(a.ID, state, nil)
	save(a.ID, state, ErrRuntimeConflict)
	state = read(a.ID)
	if len(state.Changes()) != 0 {
		t.Fatal("applied configuration still pending")
	}
	state.Draft.Domains = nil
	state.Draft.Secrets[0].Ref = "ref2"
	save(a.ID, state, nil)
	save(b.ID, other, ErrDomainTaken)
	state = read(a.ID)
	if !slices.Equal(state.Changes(), []string{"Domain demo.test", "Secret auth"}) {
		t.Fatalf("pending removals and rotation: %v", state.Changes())
	}
	state.Applied = state.Draft
	save(a.ID, state, nil)
	save(b.ID, other, nil)
	if err := s.UpsertDomain(ctx, a.ID, "old.test", false); err != nil {
		t.Fatal(err)
	}
	other = read(b.ID)
	other.Draft.Domains = []string{"old.test"}
	save(b.ID, other, ErrDomainTaken)
}

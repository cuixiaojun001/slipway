package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sort"
)

var ErrRuntimeConflict = errors.New("runtime configuration has changed")
var ErrDomainTaken = errors.New("domain already in use")

// RuntimeSecret contains a reference to an immutable, namespace-local Secret.
// Secret bytes never enter the stored application configuration.
type RuntimeSecret struct {
	Name string   `json:"name"`
	Path string   `json:"path"`
	Keys []string `json:"keys"`
	Ref  string   `json:"ref,omitempty"`
}
type RuntimeConfigMap struct {
	Name string            `json:"name"`
	Path string            `json:"path"`
	Data map[string]string `json:"data"`
}
type RuntimeClaim struct {
	Name      string `json:"name"`
	Path      string `json:"path"`
	Existing  bool   `json:"existing"`
	SinglePod bool   `json:"singlePod,omitempty"` // Derived from an existing volume by the cluster client.
	SizeGi    int    `json:"sizeGi,omitempty"`
	Mode      string `json:"mode,omitempty"`
	Class     string `json:"storageClass,omitempty"`
}
type StartupProbe struct {
	Path     string `json:"path"`
	Period   int    `json:"periodSeconds"`
	Failures int    `json:"failureThreshold"`
}
type RuntimeConfig struct {
	Port        int                `json:"port"`   // zero inherits the detected port
	CPU         int                `json:"cpu"`    // millicores, zero keeps the workload default
	Memory      int                `json:"memory"` // MiB
	Replicas    int                `json:"replicas"`
	Domains     []string           `json:"domains,omitempty"`
	ConfigMaps  []RuntimeConfigMap `json:"configMaps,omitempty"`
	Secrets     []RuntimeSecret    `json:"secrets,omitempty"`
	Claims      []RuntimeClaim     `json:"claims,omitempty"`
	Labels      map[string]string  `json:"labels,omitempty"`
	Annotations map[string]string  `json:"annotations,omitempty"`
	Probe       *StartupProbe      `json:"startupProbe,omitempty"`
}
type RuntimeState struct {
	Revision int64
	Draft    RuntimeConfig
	Applied  RuntimeConfig
}

func (s *Store) Runtime(ctx context.Context, id int64) (RuntimeState, error) {
	var state RuntimeState
	var draft, applied []byte
	err := s.db.QueryRowContext(ctx, `SELECT revision,draft,applied FROM project_runtime WHERE project_id=?`, id).Scan(&state.Revision, &draft, &applied)
	if errors.Is(err, sql.ErrNoRows) {
		state.Draft.Replicas = 1
		state.Applied.Replicas = 1
		return state, nil
	}
	if err != nil {
		return state, err
	}
	if err = json.Unmarshal(draft, &state.Draft); err != nil {
		return state, fmt.Errorf("decode runtime draft: %w", err)
	}
	if err = json.Unmarshal(applied, &state.Applied); err != nil {
		return state, fmt.Errorf("decode applied runtime: %w", err)
	}
	return state, nil
}

func runtimeDiff[T any](prefix string, a, b []T, key func(T) string) []string {
	left, right := map[string]T{}, map[string]T{}
	for _, x := range a {
		left[key(x)] = x
	}
	for _, x := range b {
		right[key(x)] = x
	}
	var names []string
	for n, v := range left {
		if x, ok := right[n]; !ok || !reflect.DeepEqual(x, v) {
			names = append(names, prefix+" "+n)
		}
	}
	for n := range right {
		if _, ok := left[n]; !ok {
			names = append(names, prefix+" "+n)
		}
	}
	return names
}
func (r RuntimeState) Changes() []string {
	a, b := r.Draft, r.Applied
	out := []string{}
	for k, different := range map[string]bool{
		"port": a.Port != b.Port, "cpu": a.CPU != b.CPU, "memory": a.Memory != b.Memory,
		"scaler": a.Replicas != b.Replicas, "startup-probe": !reflect.DeepEqual(a.Probe, b.Probe),
	} {
		if different {
			out = append(out, k)
		}
	}
	for _, kv := range []struct {
		name           string
		draft, applied map[string]string
	}{{"labels", a.Labels, b.Labels}, {"annotations", a.Annotations, b.Annotations}} {
		for k, v := range kv.draft {
			if val, ok := kv.applied[k]; !ok || val != v {
				out = append(out, kv.name+" "+k)
			}
		}
		for k := range kv.applied {
			if _, ok := kv.draft[k]; !ok {
				out = append(out, kv.name+" "+k)
			}
		}
	}
	out = append(out, runtimeDiff("ConfigMap", a.ConfigMaps, b.ConfigMaps, func(v RuntimeConfigMap) string { return v.Name })...)
	out = append(out, runtimeDiff("Secret", a.Secrets, b.Secrets, func(v RuntimeSecret) string { return v.Name })...)
	out = append(out, runtimeDiff("PVC", a.Claims, b.Claims, func(v RuntimeClaim) string { return v.Name })...)
	out = append(out, runtimeDiff("Domain", a.Domains, b.Domains, func(v string) string { return v })...)
	sort.Strings(out)
	return out
}

func (s *Store) PendingRuntime(ctx context.Context, id int64) ([]string, error) {
	var b []byte
	err := s.db.QueryRowContext(ctx, `SELECT pending FROM project_runtime WHERE project_id=?`, id).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var result []string
	err = json.Unmarshal(b, &result)
	return result, err
}

// SaveRuntime atomically moves the draft or applied snapshot and updates host claims.
// The caller must present the revision it read, including zero for the first save.
func (s *Store) SaveRuntime(ctx context.Context, id int64, state RuntimeState) error {
	d, err := json.Marshal(state.Draft)
	if err != nil {
		return err
	}
	a, err := json.Marshal(state.Applied)
	if err != nil {
		return err
	}
	pending, err := json.Marshal(state.Changes())
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var res sql.Result
	if state.Revision == 0 {
		res, err = tx.ExecContext(ctx, `INSERT INTO project_runtime(project_id,revision,draft,applied,pending) VALUES(?,1,?,?,?) ON CONFLICT(project_id) DO NOTHING`, id, string(d), string(a), string(pending))
	} else {
		res, err = tx.ExecContext(ctx, `UPDATE project_runtime SET revision=revision+1,draft=?,applied=?,pending=? WHERE project_id=? AND revision=?`, string(d), string(a), string(pending), id, state.Revision)
	}
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrRuntimeConflict
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM runtime_hosts WHERE project_id=?`, id); err != nil {
		return err
	}
	hosts := slices.Concat(state.Draft.Domains, state.Applied.Domains)
	sort.Strings(hosts)
	for _, host := range slices.Compact(hosts) {
		res, err := tx.ExecContext(ctx, `INSERT INTO runtime_hosts(host,project_id) SELECT ?,? WHERE NOT EXISTS (SELECT 1 FROM domains WHERE host=? COLLATE NOCASE) ON CONFLICT(host) DO NOTHING`, host, id, host)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			return ErrDomainTaken
		}
	}
	return tx.Commit()
}

package store

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

//go:embed schema.sql
var schemaFS embed.FS

var ErrNotFound = errors.New("store: not found")

const (
	StatusBuilding  = "building"
	StatusDeploying = "deploying"
	StatusRunning   = "running"
	StatusFailed    = "failed"

	SourceTarball = "tarball"
	SourceGit     = "git"

	KindPostgres = "postgres"

	BindingLiteral = "literal"
	BindingService = "service"
)

type Store struct {
	db *sql.DB
}

func Open(ctx context.Context, path string) (*Store, error) {
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)")
	if err != nil {
		return nil, err
	}
	// SQLite allows one writer at a time; a single connection keeps that rule implicit.
	db.SetMaxOpenConns(1)
	if err := migrate(ctx, db); err != nil {
		db.Close()
		return nil, err
	}
	if err := addColumnIfMissing(ctx, db, "deployments", "port", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		db.Close()
		return nil, err
	}
	for _, c := range [][3]string{{"projects", "repo", "TEXT NOT NULL DEFAULT ''"}, {"projects", "auto_deploy", "INTEGER NOT NULL DEFAULT 0"}, {"projects", "branch", "TEXT NOT NULL DEFAULT ''"}, {"projects", "personal_owner", "TEXT NOT NULL DEFAULT ''"}} {
		if err := addColumnIfMissing(ctx, db, c[0], c[1], c[2]); err != nil {
			db.Close()
			return nil, err
		}
	}
	return &Store{db: db}, nil
}

// addColumnIfMissing lets older databases pick up new columns without a rebuild.
func addColumnIfMissing(ctx context.Context, db *sql.DB, table, column, definition string) error {
	var count int
	if err := db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM pragma_table_info(?) WHERE name = ?`, table, column).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	_, err := db.ExecContext(ctx, fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s", table, column, definition))
	return err
}

func (s *Store) Close() error { return s.db.Close() }

func migrate(ctx context.Context, db *sql.DB) error {
	raw, err := schemaFS.ReadFile("schema.sql")
	if err != nil {
		return err
	}
	for _, stmt := range strings.Split(string(raw), ";\n") {
		if strings.TrimSpace(stmt) == "" {
			continue
		}
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("migrate: %w", err)
		}
	}
	return nil
}

type scanner interface{ Scan(dest ...any) error }

func mapErr(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func formatTime(t time.Time) string { return t.UTC().Format(time.RFC3339) }

func parseTime(s string) time.Time {
	t, _ := time.Parse(time.RFC3339, s)
	return t
}

type Project struct {
	PersonalOwner string // personal workspace owner, empty for the shared workspace
	ID            int64
	Name          string
	Repo          string // linked GitHub repository as owner/name, empty when none
	Branch        string // branch to build for linked repositories; empty means the default branch
	AutoDeploy    bool
	CreatedAt     time.Time
}

const projectCols = `id, name, repo, branch, auto_deploy, created_at, personal_owner`

func scanProject(row scanner) (*Project, error) {
	var p Project
	var created string
	var auto int
	if err := row.Scan(&p.ID, &p.Name, &p.Repo, &p.Branch, &auto, &created, &p.PersonalOwner); err != nil {
		return nil, mapErr(err)
	}
	p.AutoDeploy = auto != 0
	p.CreatedAt = parseTime(created)
	return &p, nil
}

// SetProjectRepo links (or with an empty repo, unlinks) a GitHub repository.
func (s *Store) SetProjectRepo(ctx context.Context, id int64, repo, branch string, autoDeploy bool) error {
	if repo == "" {
		branch, autoDeploy = "", false
	}
	_, err := s.db.ExecContext(ctx, `UPDATE projects SET repo = ?, branch = ?, auto_deploy = ? WHERE id = ?`, repo, branch, autoDeploy, id)
	return err
}

// FindProjectByRepo returns the project linked to a GitHub repository, if any.
func (s *Store) FindProjectByRepo(ctx context.Context, repo string) (*Project, error) {
	return scanProject(s.db.QueryRowContext(ctx, `SELECT `+projectCols+` FROM projects WHERE repo = ? COLLATE NOCASE`, repo))
}

func (s *Store) CreateProject(ctx context.Context, name string) (*Project, error) {
	return s.CreateProjectInWorkspace(ctx, name, "")
}

func (s *Store) CreateProjectInWorkspace(ctx context.Context, name, personalOwner string) (*Project, error) {
	p := &Project{Name: name, CreatedAt: time.Now(), PersonalOwner: personalOwner}
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO projects (name, created_at, personal_owner) VALUES (?, ?, ?)`, name, formatTime(p.CreatedAt), personalOwner)
	if err != nil {
		return nil, err
	}
	if p.ID, err = res.LastInsertId(); err != nil {
		return nil, err
	}
	return p, nil
}

func (s *Store) GetProject(ctx context.Context, name string) (*Project, error) {
	return scanProject(s.db.QueryRowContext(ctx,
		`SELECT `+projectCols+` FROM projects WHERE name = ?`, name))
}

func (s *Store) ListProjects(ctx context.Context) ([]Project, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+projectCols+` FROM projects ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Project
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

type Deployment struct {
	ID           int64
	ProjectID    int64
	Status       string
	Source       string
	GitURL       string
	Image        string
	Framework    string
	Port         int
	ErrorSummary string
	CreatedAt    time.Time
	FinishedAt   time.Time
}

const deploymentCols = `id, project_id, status, source, git_url, image, framework, port, error_summary, created_at, finished_at`

func scanDeployment(row scanner) (*Deployment, error) {
	var d Deployment
	var created, finished string
	err := row.Scan(&d.ID, &d.ProjectID, &d.Status, &d.Source, &d.GitURL, &d.Image,
		&d.Framework, &d.Port, &d.ErrorSummary, &created, &finished)
	if err != nil {
		return nil, mapErr(err)
	}
	d.CreatedAt, d.FinishedAt = parseTime(created), parseTime(finished)
	return &d, nil
}

func (s *Store) CreateDeployment(ctx context.Context, projectID int64, source, gitURL, framework string, port int) (*Deployment, error) {
	d := &Deployment{
		ProjectID: projectID,
		Status:    StatusBuilding,
		Source:    source,
		GitURL:    gitURL,
		Framework: framework,
		Port:      port,
		CreatedAt: time.Now(),
	}
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO deployments (project_id, status, source, git_url, framework, port, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		projectID, d.Status, source, gitURL, framework, port, formatTime(d.CreatedAt))
	if err != nil {
		return nil, err
	}
	if d.ID, err = res.LastInsertId(); err != nil {
		return nil, err
	}
	return d, nil
}

func (s *Store) GetDeployment(ctx context.Context, id int64) (*Deployment, error) {
	return scanDeployment(s.db.QueryRowContext(ctx,
		`SELECT `+deploymentCols+` FROM deployments WHERE id = ?`, id))
}

func (s *Store) ListDeployments(ctx context.Context, projectID int64) ([]Deployment, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+deploymentCols+` FROM deployments WHERE project_id = ? ORDER BY id DESC`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Deployment
	for rows.Next() {
		d, err := scanDeployment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *d)
	}
	return out, rows.Err()
}

// DeploymentWithProject is a deployment annotated with its project name for cross-project views.
type DeploymentWithProject struct {
	Deployment
	ProjectName string
}

func (s *Store) ListRecentDeployments(ctx context.Context, limit int) ([]DeploymentWithProject, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT d.id, d.project_id, p.name, d.status, d.source, d.git_url, d.image, d.framework, d.port,
		        d.error_summary, d.created_at, d.finished_at
		 FROM deployments d JOIN projects p ON p.id = d.project_id
		 ORDER BY d.id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DeploymentWithProject
	for rows.Next() {
		var d DeploymentWithProject
		var created, finished string
		if err := rows.Scan(&d.ID, &d.ProjectID, &d.ProjectName, &d.Status, &d.Source, &d.GitURL, &d.Image,
			&d.Framework, &d.Port, &d.ErrorSummary, &created, &finished); err != nil {
			return nil, err
		}
		d.CreatedAt, d.FinishedAt = parseTime(created), parseTime(finished)
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Store) SetDeploymentImage(ctx context.Context, id int64, image string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE deployments SET image = ? WHERE id = ?`, image, id)
	return err
}

// SetDeploymentStatus records a status change; running and failed are terminal and get a finished_at.
func (s *Store) SetDeploymentStatus(ctx context.Context, id int64, status, errSummary string) error {
	finished := ""
	if status == StatusRunning || status == StatusFailed {
		finished = formatTime(time.Now())
	}
	_, err := s.db.ExecContext(ctx,
		`UPDATE deployments SET status = ?, error_summary = ?, finished_at = ? WHERE id = ?`,
		status, errSummary, finished, id)
	return err
}

type Domain struct {
	ID        int64
	ProjectID int64
	Host      string
	TLS       bool
}

func (s *Store) UpsertDomain(ctx context.Context, projectID int64, host string, tls bool) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO domains (project_id, host, tls) VALUES (?, ?, ?)
		 ON CONFLICT(project_id) DO UPDATE SET host = excluded.host, tls = excluded.tls`,
		projectID, host, tls)
	return err
}

func (s *Store) GetDomain(ctx context.Context, projectID int64) (*Domain, error) {
	var d Domain
	var tls int
	err := s.db.QueryRowContext(ctx,
		`SELECT id, project_id, host, tls FROM domains WHERE project_id = ?`, projectID,
	).Scan(&d.ID, &d.ProjectID, &d.Host, &tls)
	if err != nil {
		return nil, mapErr(err)
	}
	d.TLS = tls != 0
	return &d, nil
}

type Service struct {
	ID        int64
	ProjectID int64
	Kind      string
	DBName    string
	DBUser    string
	SecretRef string
	CreatedAt time.Time
}

func (s *Store) CreateService(ctx context.Context, projectID int64, kind, dbName, dbUser, secretRef string) (*Service, error) {
	svc := &Service{
		ProjectID: projectID,
		Kind:      kind,
		DBName:    dbName,
		DBUser:    dbUser,
		SecretRef: secretRef,
		CreatedAt: time.Now(),
	}
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO services (project_id, kind, db_name, db_user, secret_ref, created_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		projectID, kind, dbName, dbUser, secretRef, formatTime(svc.CreatedAt))
	if err != nil {
		return nil, err
	}
	if svc.ID, err = res.LastInsertId(); err != nil {
		return nil, err
	}
	return svc, nil
}

// GetService returns the project's database; v1 allows one per project.
func (s *Store) GetService(ctx context.Context, projectID int64) (*Service, error) {
	var svc Service
	var created string
	err := s.db.QueryRowContext(ctx,
		`SELECT id, project_id, kind, db_name, db_user, secret_ref, created_at FROM services WHERE project_id = ?`,
		projectID,
	).Scan(&svc.ID, &svc.ProjectID, &svc.Kind, &svc.DBName, &svc.DBUser, &svc.SecretRef, &created)
	if err != nil {
		return nil, mapErr(err)
	}
	svc.CreatedAt = parseTime(created)
	return &svc, nil
}

type EnvBinding struct {
	ProjectID int64
	Key       string
	Source    string
	Value     string
}

// SetEnvBinding upserts; value is a literal or a Secret reference depending on source.
func (s *Store) SetEnvBinding(ctx context.Context, projectID int64, key, source, value string) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO env_bindings (project_id, key, source, value) VALUES (?, ?, ?, ?)
		 ON CONFLICT(project_id, key) DO UPDATE SET source = excluded.source, value = excluded.value`,
		projectID, key, source, value)
	return err
}

// GetSetting returns "" when the key is unset.
func (s *Store) GetSetting(ctx context.Context, key string) (string, error) {
	var value string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return value, err
}

func (s *Store) SetSetting(ctx context.Context, key, value string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

func (s *Store) DeleteSettings(ctx context.Context, prefix string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM settings WHERE key LIKE ?`, prefix+"%")
	return err
}

func (s *Store) DeleteEnvBinding(ctx context.Context, projectID int64, key string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM env_bindings WHERE project_id = ? AND key = ?`, projectID, key)
	return err
}

// DeleteProject removes the project; deployments, domains, services and bindings cascade.
func (s *Store) DeleteProject(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM projects WHERE id = ?`, id)
	return err
}

func (s *Store) ListEnvBindings(ctx context.Context, projectID int64) ([]EnvBinding, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT project_id, key, source, value FROM env_bindings WHERE project_id = ? ORDER BY key`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []EnvBinding
	for rows.Next() {
		var b EnvBinding
		if err := rows.Scan(&b.ProjectID, &b.Key, &b.Source, &b.Value); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

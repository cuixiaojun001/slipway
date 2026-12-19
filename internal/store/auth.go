package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

const (
	RoleAdmin  = "admin"
	RoleMember = "member"
)

type User struct {
	Email     string    `json:"email"`
	Role      string    `json:"role"`
	CreatedAt time.Time `json:"createdAt"`
}

func (s *Store) CountUsers(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&n)
	return n, err
}

func (s *Store) UpsertUser(ctx context.Context, email, role string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO users (email, role, created_at) VALUES (?, ?, ?)
		ON CONFLICT(email) DO UPDATE SET role = excluded.role`, email, role, formatTime(time.Now()))
	return err
}

func (s *Store) GetUser(ctx context.Context, email string) (*User, error) {
	var u User
	var created string
	err := s.db.QueryRowContext(ctx, `SELECT email, role, created_at FROM users WHERE email = ?`, email).Scan(&u.Email, &u.Role, &created)
	if err != nil {
		return nil, mapErr(err)
	}
	u.CreatedAt = parseTime(created)
	return &u, nil
}

func (s *Store) ListUsers(ctx context.Context) ([]User, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT email, role, created_at FROM users ORDER BY email`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []User
	for rows.Next() {
		var u User
		var created string
		if err := rows.Scan(&u.Email, &u.Role, &created); err != nil {
			return nil, err
		}
		u.CreatedAt = parseTime(created)
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *Store) DeleteUser(ctx context.Context, email string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM users WHERE email = ?`, email)
	return err
}

// CreateSession stores a hashed session token and returns its expiry.
func (s *Store) CreateSession(ctx context.Context, email, tokenHash string, ttl time.Duration) (time.Time, error) {
	exp := time.Now().Add(ttl)
	_, err := s.db.ExecContext(ctx, `INSERT INTO sessions (token_hash, email, expires_at, created_at) VALUES (?, ?, ?, ?)
		ON CONFLICT(token_hash) DO UPDATE SET email = excluded.email, expires_at = excluded.expires_at`,
		tokenHash, email, formatTime(exp), formatTime(time.Now()))
	return exp, err
}

// SessionEmail resolves a session token hash to its user, enforcing expiry.
func (s *Store) SessionEmail(ctx context.Context, tokenHash string) (string, error) {
	var email, exp string
	err := s.db.QueryRowContext(ctx, `SELECT email, expires_at FROM sessions WHERE token_hash = ?`, tokenHash).Scan(&email, &exp)
	if err != nil {
		return "", mapErr(err)
	}
	if time.Now().After(parseTime(exp)) {
		_ = s.DeleteSession(ctx, tokenHash)
		return "", ErrNotFound
	}
	return email, nil
}

func (s *Store) DeleteSession(ctx context.Context, tokenHash string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, tokenHash)
	return err
}

type PersonalToken struct {
	ID         int64     `json:"id"`
	Email      string    `json:"email"`
	Name       string    `json:"name"`
	CreatedAt  time.Time `json:"createdAt"`
	LastUsedAt time.Time `json:"lastUsedAt,omitempty"`
}

func (s *Store) CreatePersonalToken(ctx context.Context, email, name, tokenHash string) (int64, error) {
	res, err := s.db.ExecContext(ctx, `INSERT INTO personal_tokens (email, name, token_hash, created_at) VALUES (?, ?, ?, ?)`,
		email, name, tokenHash, formatTime(time.Now()))
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// PersonalTokenEmail resolves a hashed personal token to its owner and records use.
func (s *Store) PersonalTokenEmail(ctx context.Context, tokenHash string) (string, int64, error) {
	var email string
	var id int64
	err := s.db.QueryRowContext(ctx, `SELECT id, email FROM personal_tokens WHERE token_hash = ?`, tokenHash).Scan(&id, &email)
	if err != nil {
		return "", 0, mapErr(err)
	}
	_, _ = s.db.ExecContext(ctx, `UPDATE personal_tokens SET last_used_at = ? WHERE id = ?`, formatTime(time.Now()), id)
	return email, id, nil
}

func (s *Store) ListPersonalTokens(ctx context.Context, email string) ([]PersonalToken, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, email, name, created_at, last_used_at FROM personal_tokens WHERE email = ? ORDER BY id DESC`, email)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PersonalToken
	for rows.Next() {
		var t PersonalToken
		var created, used string
		if err := rows.Scan(&t.ID, &t.Email, &t.Name, &created, &used); err != nil {
			return nil, err
		}
		t.CreatedAt, t.LastUsedAt = parseTime(created), parseTime(used)
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) DeletePersonalToken(ctx context.Context, id int64, email string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM personal_tokens WHERE id = ? AND email = ?`, id, email)
	return err
}

const (
	DevicePending    = "pending"
	DeviceAuthorized = "authorized"
)

// CreateDeviceCode registers a CLI login request; userCode is what the user types.
func (s *Store) CreateDeviceCode(ctx context.Context, codeHash, userCode string, ttl time.Duration) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO device_codes (code_hash, user_code, expires_at, created_at) VALUES (?, ?, ?, ?)`,
		codeHash, userCode, formatTime(time.Now().Add(ttl)), formatTime(time.Now()))
	return err
}

// AuthorizeDeviceCode binds a pending user code to the signed-in email.
func (s *Store) AuthorizeDeviceCode(ctx context.Context, userCode, email string) error {
	var exp string
	err := s.db.QueryRowContext(ctx, `SELECT expires_at FROM device_codes WHERE user_code = ?`, userCode).Scan(&exp)
	if err != nil {
		return mapErr(err)
	}
	if time.Now().After(parseTime(exp)) {
		return errors.New("code expired")
	}
	_, err = s.db.ExecContext(ctx, `UPDATE device_codes SET email = ? WHERE user_code = ?`, email, userCode)
	return err
}

// DeviceCodeStatus reports pending, authorized, or an error for unknown/expired codes.
func (s *Store) DeviceCodeStatus(ctx context.Context, codeHash string) (string, string, error) {
	var email, exp string
	err := s.db.QueryRowContext(ctx, `SELECT email, expires_at FROM device_codes WHERE code_hash = ?`, codeHash).Scan(&email, &exp)
	if err != nil {
		return "", "", mapErr(err)
	}
	if time.Now().After(parseTime(exp)) {
		return "", "", errors.New("code expired")
	}
	if email == "" {
		return DevicePending, "", nil
	}
	return DeviceAuthorized, email, nil
}

func (s *Store) DeleteDeviceCode(ctx context.Context, codeHash string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM device_codes WHERE code_hash = ?`, codeHash)
	return err
}

type ProjectMember struct {
	Email     string    `json:"email"`
	Role      string    `json:"role"`
	CreatedAt time.Time `json:"createdAt"`
}

func (s *Store) AddProjectMember(ctx context.Context, projectID int64, email, role string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO project_members (project_id, email, role, created_at) VALUES (?, ?, ?, ?)
		ON CONFLICT(project_id, email) DO UPDATE SET role = excluded.role`,
		projectID, strings.ToLower(email), role, formatTime(time.Now()))
	return err
}

func (s *Store) RemoveProjectMember(ctx context.Context, projectID int64, email string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM project_members WHERE project_id = ? AND email = ?`, projectID, strings.ToLower(email))
	return err
}

func (s *Store) ListProjectMembers(ctx context.Context, projectID int64) ([]ProjectMember, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT email, role, created_at FROM project_members WHERE project_id = ? ORDER BY email`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ProjectMember
	for rows.Next() {
		var m ProjectMember
		var created string
		if err := rows.Scan(&m.Email, &m.Role, &created); err != nil {
			return nil, err
		}
		m.CreatedAt = parseTime(created)
		out = append(out, m)
	}
	return out, rows.Err()
}

// ProjectRole returns the caller's role in a project, or "" when they are not a member.
func (s *Store) ProjectRole(ctx context.Context, projectID int64, email string) (string, error) {
	var role string
	err := s.db.QueryRowContext(ctx, `SELECT role FROM project_members WHERE project_id = ? AND email = ?`,
		projectID, strings.ToLower(email)).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return role, err
}

// AccessibleProjectIDs lists the projects a user belongs to.
func (s *Store) AccessibleProjectIDs(ctx context.Context, email string) (map[int64]bool, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT project_id FROM project_members WHERE email = ?`, strings.ToLower(email))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

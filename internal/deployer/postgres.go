package deployer

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strings"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/cuixiaojun001/slipway/internal/naming"
	"github.com/cuixiaojun001/slipway/internal/store"

	// Registers the "pgx" database/sql driver.
	_ "github.com/jackc/pgx/v5/stdlib"
)

// PostgresProvisioner creates one database and login per project on the shared Postgres.
type PostgresProvisioner struct {
	host      string
	port      string
	adminUser string
	password  string
	adminDB   string
	kube      *Kube
	store     *store.Store
}

func NewPostgresProvisioner(host, port, adminUser, password, adminDB string, kube *Kube, st *store.Store) *PostgresProvisioner {
	return &PostgresProvisioner{host: host, port: port, adminUser: adminUser, password: password, adminDB: adminDB, kube: kube, store: st}
}

func (p *PostgresProvisioner) adminDSN() string {
	return fmt.Sprintf("postgres://%s:%s@%s:%s/%s?sslmode=disable",
		p.adminUser, url.QueryEscape(p.password), p.host, p.port, p.adminDB)
}

func (p *PostgresProvisioner) Provision(ctx context.Context, project *store.Project) (*store.Service, error) {
	if existing, err := p.store.GetService(ctx, project.ID); err == nil {
		return existing, nil
	}
	ns := naming.Namespace(project.ID)
	if err := p.kube.EnsureNamespace(ctx, ns); err != nil {
		return nil, err
	}

	name := fmt.Sprintf("prj_%d", project.ID)
	secretName := naming.DBSecretName(project.ID)
	if secret, err := p.kube.client.CoreV1().Secrets(ns).Get(ctx, secretName, metav1.GetOptions{}); err == nil {
		if pw, ok := secret.Data["PASSWORD"]; ok {
			return p.record(ctx, project, name, string(pw), secretName)
		}
	}

	password, err := randomHex(24)
	if err != nil {
		return nil, err
	}
	admin, err := sql.Open("pgx", p.adminDSN())
	if err != nil {
		return nil, err
	}
	defer admin.Close()
	// Identifiers are built from the numeric project id, so quoting them is sufficient.
	for _, stmt := range []string{
		fmt.Sprintf(`CREATE ROLE %s LOGIN PASSWORD '%s'`, name, password),
		fmt.Sprintf(`CREATE DATABASE %s OWNER %s`, name, name),
	} {
		if _, err := admin.ExecContext(ctx, stmt); err != nil {
			return nil, fmt.Errorf("%s: %w", stmt[:len(stmt)-len(password)-2], err)
		}
	}
	return p.record(ctx, project, name, password, secretName)
}

func (p *PostgresProvisioner) record(ctx context.Context, project *store.Project, name, password, secretName string) (*store.Service, error) {
	ns := naming.Namespace(project.ID)
	dsn := fmt.Sprintf("postgresql://%s:%s@%s:%s/%s?sslmode=disable", name, password, p.host, p.port, name)
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: secretName, Namespace: ns},
		Type:       corev1.SecretTypeOpaque,
		Data: map[string][]byte{
			"DATABASE_URL": []byte(dsn),
			"PASSWORD":     []byte(password),
			"HOST":         []byte(p.host),
			"PORT":         []byte(p.port),
			"DATABASE":     []byte(name),
			"USER":         []byte(name),
		},
	}
	if _, err := p.kube.client.CoreV1().Secrets(ns).Create(ctx, secret, metav1.CreateOptions{}); err != nil {
		return nil, fmt.Errorf("create secret %s: %w", secretName, err)
	}
	if _, err := p.store.CreateService(ctx, project.ID, store.KindPostgres, name, name, secretName); err != nil {
		return nil, err
	}
	if err := p.store.SetEnvBinding(ctx, project.ID, "DATABASE_URL", store.BindingService, secretName); err != nil {
		return nil, err
	}
	svc, err := p.store.GetService(ctx, project.ID)
	if err != nil {
		return nil, err
	}
	return svc, nil
}

// Deprovision drops the project's database and login; it is a no-op without a database.
func (p *PostgresProvisioner) Deprovision(ctx context.Context, project *store.Project) error {
	svc, err := p.store.GetService(ctx, project.ID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil
		}
		return err
	}
	admin, err := sql.Open("pgx", p.adminDSN())
	if err != nil {
		return err
	}
	defer admin.Close()
	for _, stmt := range []string{
		fmt.Sprintf(`DROP DATABASE %s WITH (FORCE)`, quoteIdent(svc.DBName)),
		fmt.Sprintf(`DROP ROLE %s`, quoteIdent(svc.DBUser)),
	} {
		if _, err := admin.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("%s: %w", stmt, err)
		}
	}
	return nil
}

func quoteIdent(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

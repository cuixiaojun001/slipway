package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"

	"github.com/cuixiaojun001/slipway/internal/api"
	"github.com/cuixiaojun001/slipway/internal/deployer"
	"github.com/cuixiaojun001/slipway/internal/github"
	"github.com/cuixiaojun001/slipway/internal/store"
)

func main() {
	if err := run(); err != nil {
		slog.Error("server exited", "err", err)
		os.Exit(1)
	}
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func run() error {
	token := os.Getenv("SLIPWAY_TOKEN")
	if token == "" {
		return errors.New("SLIPWAY_TOKEN is required")
	}
	baseDomain := env("SLIPWAY_BASE_DOMAIN", "127.0.0.1.nip.io")

	st, err := store.Open(context.Background(), env("SLIPWAY_DB_PATH", "./slipway.db"))
	if err != nil {
		return err
	}
	defer st.Close()

	var dep api.Deployer
	var prov api.DBProvisioner
	if buildkitAddr := os.Getenv("SLIPWAY_BUILDKIT_ADDR"); buildkitAddr != "" {
		kube, err := deployer.NewKube()
		if err != nil {
			return err
		}
		dep = deployer.New(deployer.Config{
			BuildKitAddr: buildkitAddr,
			Registry:     env("SLIPWAY_REGISTRY", "registry.slipway.local:5000"),
			BaseDomain:   baseDomain,
			IngressClass: env("SLIPWAY_INGRESS_CLASS", "traefik"),
			TLS:          os.Getenv("SLIPWAY_TLS") == "true",
		}, st, kube)
		if host := os.Getenv("SLIPWAY_POSTGRES_HOST"); host != "" {
			prov = deployer.NewPostgresProvisioner(
				host, env("SLIPWAY_POSTGRES_PORT", "5432"), env("SLIPWAY_POSTGRES_USER", "postgres"),
				os.Getenv("SLIPWAY_POSTGRES_PASSWORD"), env("SLIPWAY_POSTGRES_ADMIN_DB", "postgres"), kube, st)
		}
	}

	srv := api.New(st, api.Config{
		Token:      token,
		BaseDomain: baseDomain,
		TLS:        os.Getenv("SLIPWAY_TLS") == "true",
		PublicURL:  env("SLIPWAY_PUBLIC_API_URL", ""),
	}, dep, prov)
	if appID := os.Getenv("SLIPWAY_GITHUB_APP_ID"); appID != "" && os.Getenv("SLIPWAY_GITHUB_PRIVATE_KEY") != "" {
		srv.SetGitHub(github.New(appID, []byte(os.Getenv("SLIPWAY_GITHUB_PRIVATE_KEY")), os.Getenv("SLIPWAY_GITHUB_WEBHOOK_SECRET"), env("SLIPWAY_GITHUB_APP_SLUG", "")))
	}
	addr := env("SLIPWAY_LISTEN_ADDR", ":8080")
	slog.Info("slipway server listening", "addr", addr, "deployer", fmt.Sprintf("%T", dep), "provisioner", fmt.Sprintf("%T", prov))
	return http.ListenAndServe(addr, srv.Handler())
}

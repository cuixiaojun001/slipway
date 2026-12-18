package deployer

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/cuixiaojun001/slipway/internal/api"
	"github.com/cuixiaojun001/slipway/internal/build"
	"github.com/cuixiaojun001/slipway/internal/deploy"
	"github.com/cuixiaojun001/slipway/internal/detect"
	"github.com/cuixiaojun001/slipway/internal/naming"
	"github.com/cuixiaojun001/slipway/internal/store"
)

type Config struct {
	BuildKitAddr string
	Registry     string
	BaseDomain   string
	IngressClass string
}

type Deployer struct {
	cfg   Config
	store *store.Store
	kube  *Kube
}

func New(cfg Config, st *store.Store, kube *Kube) *Deployer {
	return &Deployer{cfg: cfg, store: st, kube: kube}
}

func (d *Deployer) Image(projectID, deploymentID int64) string {
	return fmt.Sprintf("%s/slipway/prj-%d:d%d", d.cfg.Registry, projectID, deploymentID)
}

// Deploy builds the source, pushes the image and rolls out the Application.
func (d *Deployer) Deploy(ctx context.Context, req api.DeployRequest) (string, error) {
	image := d.Image(req.Project.ID, req.DeploymentID)

	dockerfile, err := d.prepareContext(req)
	if err != nil {
		return "", err
	}
	req.Logs.Printf("building %s", image)
	if err := Build(ctx, d.cfg.BuildKitAddr, req.Dir, dockerfile, image, req.Logs); err != nil {
		return "", fmt.Errorf("build: %w", err)
	}
	req.Logs.Printf("pushed %s", image)

	if req.MarkDeploying != nil {
		req.MarkDeploying()
	}
	envKeys, err := d.kube.EnsureEnvSecret(ctx, req.Project.ID, d.store)
	if err != nil {
		return "", fmt.Errorf("env secret: %w", err)
	}
	ns := naming.Namespace(req.Project.ID)
	host := req.Project.Name + "." + d.cfg.BaseDomain
	if err := d.kube.EnsureIngress(ctx, ns, host, deploy.ComponentName, req.Detect.Port, d.cfg.IngressClass); err != nil {
		return "", fmt.Errorf("ensure ingress: %w", err)
	}
	app, err := deploy.Application(deploy.AppSpec{
		ProjectID:   req.Project.ID,
		ProjectName: req.Project.Name,
		Image:       image,
		Port:        req.Detect.Port,
		EnvSecret:   naming.EnvSecretName(req.Project.ID),
		EnvKeys:     envKeys,
	})
	if err != nil {
		return "", err
	}
	if err := d.kube.ApplyApplication(ctx, ns, app); err != nil {
		return "", fmt.Errorf("apply application: %w", err)
	}
	req.Logs.Printf("rolling out in namespace %s", ns)
	if err := d.kube.WaitForApplication(ctx, ns, naming.AppName(req.Project.Name), 10*time.Minute, req.Logs); err != nil {
		return "", err
	}
	if err := d.kube.WaitForEndpoints(ctx, ns, deploy.ComponentName, 5*time.Minute); err != nil {
		return "", err
	}
	return image, nil
}

// prepareContext returns the Dockerfile to build, generating one when the project has none.
func (d *Deployer) prepareContext(req api.DeployRequest) (string, error) {
	if req.Detect.Framework == detect.Dockerfile {
		return filepath.Join(req.Dir, "Dockerfile"), nil
	}
	df, err := build.Dockerfile(os.DirFS(req.Dir), req.Detect)
	if err != nil {
		return "", err
	}
	if req.Detect.Framework == detect.Vite {
		if err := os.MkdirAll(filepath.Join(req.Dir, filepath.Dir(build.NginxConfPath)), 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(filepath.Join(req.Dir, build.NginxConfPath), []byte(build.NginxConf), 0o644); err != nil {
			return "", err
		}
	}
	path := filepath.Join(req.Dir, "Dockerfile")
	if err := os.WriteFile(path, []byte(df), 0o644); err != nil {
		return "", err
	}
	req.Logs.Printf("generated a Dockerfile for %s", req.Detect.Framework)
	return path, nil
}

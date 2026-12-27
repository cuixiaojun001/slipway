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
	TLS          bool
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
	if err := Build(ctx, d.cfg.BuildKitAddr, req.Dir, dockerfile, image, cleanProgress{req.Logs}); err != nil {
		return "", fmt.Errorf("build: %w", err)
	}
	req.Logs.Printf("pushed %s", image)

	if req.MarkDeploying != nil {
		req.MarkDeploying()
	}
	return image, d.applyAndWait(ctx, req.Project, image, req.Detect.Port, req.Logs, req.DeploymentID, false)
}

// Rollback re-applies an image that was built by an earlier deployment.
func (d *Deployer) Rollback(ctx context.Context, req api.RollbackRequest) error {
	if req.MarkDeploying != nil {
		req.MarkDeploying()
	}
	return d.applyAndWait(ctx, req.Project, req.Image, req.Port, req.Logs, req.DeploymentID, req.PreservePending)
}

// Delete removes the Application and the project namespace, which cascades the rest.
func (d *Deployer) Delete(ctx context.Context, project *store.Project) error {
	return d.kube.DeleteProject(ctx, project.ID, project.Name)
}

// applyAndWait wires env, ingress and the Application, then waits until the new pods
// actually receive traffic rather than trusting the previous endpoints.
func (d *Deployer) applyAndWait(ctx context.Context, project *store.Project, image string, port int, logs *api.LogBuffer, deploymentID int64, preservePending bool) error {
	ns := naming.Namespace(project.ID)

	state, err := d.store.Runtime(ctx, project.ID)
	if err != nil {
		return fmt.Errorf("load runtime: %w", err)
	}
	runtime := state.Draft
	if preservePending {
		runtime = state.Applied
	}
	if runtime.Port > 0 {
		port = runtime.Port
	}
	envKeys, err := d.kube.EnsureEnvSecret(ctx, project.ID, d.store, preservePending)
	if err != nil {
		return fmt.Errorf("env secret: %w", err)
	}
	host := project.Name + "." + d.cfg.BaseDomain
	if err := d.kube.EnsureIngress(ctx, ns, host, deploy.ComponentName, port, d.cfg.IngressClass, d.cfg.TLS); err != nil {
		return fmt.Errorf("ensure ingress: %w", err)
	}
	if err := d.kube.runtimeClaims(ctx, ns, runtime.Claims, runtime.Replicas, true); err != nil {
		return err
	}
	app, err := deploy.Application(deploy.AppSpec{
		Runtime:      &runtime,
		DeploymentID: deploymentID,
		ProjectID:    project.ID,
		ProjectName:  project.Name,
		Image:        image,
		Port:         port,
		EnvSecret:    naming.EnvSecretName(project.ID),
		EnvKeys:      envKeys,
	})
	if err != nil {
		return err
	}
	if err := d.kube.ApplyApplication(ctx, ns, app); err != nil {
		return fmt.Errorf("apply application: %w", err)
	}
	logs.Printf("rolling out in namespace %s", ns)
	if err := d.kube.WaitForApplication(ctx, ns, naming.AppName(project.Name), 10*time.Minute, logs); err != nil {
		return err
	}
	if err := d.kube.WaitForRollout(ctx, ns, deploy.ComponentName, deploymentID, 10*time.Minute); err != nil {
		return err
	}
	if err := d.kube.WaitForEndpoints(ctx, ns, deploy.ComponentName, 5*time.Minute); err != nil {
		return err
	}
	if len(runtime.Domains) > 0 || len(state.Applied.Domains) > 0 {
		if err := d.ensureAdditionalIngress(ctx, ns, runtime.Domains); err != nil {
			return fmt.Errorf("ensure custom domains: %w", err)
		}
	}
	if err := d.store.UpsertDomain(ctx, project.ID, host, d.cfg.TLS); err != nil {
		return err
	}
	if !preservePending && len(state.Changes()) > 0 {
		prior := state.Applied.Secrets
		state.Applied = runtime
		if err := d.store.SaveRuntime(ctx, project.ID, state); err != nil {
			return fmt.Errorf("save deployed runtime: %w", err)
		}
		for _, v := range prior {
			retained := false
			for _, next := range runtime.Secrets {
				if next.Ref == v.Ref {
					retained = true
					break
				}
			}
			if !retained {
				if err := d.DeleteRuntimeSecret(ctx, project.ID, v.Ref); err != nil {
					logs.Printf("could not remove an obsolete runtime secret")
				}
			}
		}
	}
	return nil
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
	if req.Detect.Framework == detect.Vite || req.Detect.Framework == detect.Static {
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

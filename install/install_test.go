package install

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	networkingv1 "k8s.io/api/networking/v1"
	"sigs.k8s.io/yaml"
)

// Keep all cluster and container operations offline. Only the local manifest
// patch goes to a real kubectl, with no access to a developer's kubeconfig.
const fakeTool = `#!/bin/bash
set -eu
tool=${0##*/}
case "$tool" in
  id) echo 0 ;;
  apt-get|install) echo "unexpected $tool" >&2; exit 1 ;;
  sleep) echo "$*" >> "$OUT/sleeps" ;;
  curl)
    url=${!#}
    echo "$url" >> "$OUT/probes"
    case "$url" in
      */auth/status)
        if [[ ! -e "$OUT/ready" ]]; then
          touch "$OUT/ready"
          echo 'curl: (22) HTTP 503' >&2
          exit 22
        fi
        echo '{"login":true,"needsSetup":true}' ;;
      */.well-known/openid-configuration)
        if [[ -f "$OUT/stale" ]]; then
          echo '{"issuer":"http://dex.localhost"}'
        else
          printf '{"issuer": "%s"}\n' "${url%/.well-known/openid-configuration}"
        fi ;;
      *) echo "unexpected probe $url" >&2; exit 1 ;;
    esac ;;
  ctr) echo "$*" >> "$OUT/imports" ;;
  vela)
    if [[ "$3" != cert-manager ]]; then
      cp "$3/resources/05-deployment.yaml" "$OUT/server.yaml"
      cp "$3/resources/06-dex-ui.yaml" "$OUT/dex-ui.yaml"
      cp "$3/resources/07-dex-deployment.yaml" "$OUT/dex.yaml"
    fi ;;
  kubectl)
    case "$*" in
      'patch --local '*) exec "$KUBECTL" "$@" ;;
      'apply -f -')
        manifest="$(cat)"
        case "$manifest" in
          *'kind: Ingress'*) echo "$manifest" > "$OUT/ingress.yaml" ;;
          *'kind: ConfigMap'*'name: slipway-dex'*) exit 1 ;;
        esac ;;
      *'get deployment/kubevela-vela-core '*) echo deployment/kubevela-vela-core ;;
      *'get deployment/slipway-server '*) echo deployment/slipway-server ;;
      *'get secret slipway-secrets '*)
        if [[ -f "$OUT/deny" ]]; then echo "denied" >&2; exit 1; fi
        printf saved | base64 ;;
      *'create secret generic slipway-secrets '*) echo "$*" > "$OUT/secrets" ;;
      *'rollout restart '*) echo "$*" >> "$OUT/restarts" ;;
    esac ;;
esac
`

func installerCommand(t *testing.T, args ...string) (*exec.Cmd, string) {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"id", "curl", "sleep", "apt-get", "install", "ctr", "kubectl", "vela"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(fakeTool), 0755); err != nil {
			t.Fatal(err)
		}
	}
	kubectl, err := exec.LookPath("kubectl")
	if err != nil {
		t.Skip("kubectl is required to patch the addon locally")
	}
	cmd := exec.Command("bash", append([]string{"install.sh", "--skip-k3s", "--skip-cli"}, args...)...)
	cmd.Env = []string{"HOME=" + dir, "OUT=" + dir, "PATH=" + dir + ":/usr/bin:/bin", "KUBECONFIG=/dev/null", "KUBECTL=" + kubectl}
	return cmd, dir
}

func readOutput(t *testing.T, dir, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestInstaller(t *testing.T) {
	for _, tc := range []struct {
		name, image, policy, url string
		args                     []string
	}{
		{"bundled", "localhost:5000/slipway/server:test", "Never", "http://localhost:8080",
			[]string{"--local", "--image", "localhost:5000/slipway/server:test", "--image-tar", "install.sh"}},
		{"https", "ghcr.io/cuixiaojun001/slipway/server:dev", "Always", "https://api.apps.example.com",
			[]string{"--domain", "apps.example.com", "--email", "admin@example.com"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd, dir := installerCommand(t, tc.args...)
			output, err := cmd.CombinedOutput()
			out := string(output)
			if err != nil {
				t.Fatalf("%s: %v", out, err)
			}
			if !strings.Contains(out, "slipway login "+tc.url) || strings.Count(out, "cd my-app") != 1 || strings.Contains(out, "printf") {
				t.Fatalf("unexpected installer instructions: %s", out)
			}
			if strings.Count(readOutput(t, dir, "secrets"), "=saved") != 3 ||
				!strings.Contains(readOutput(t, dir, "restarts"), "deployment/slipway-server") {
				t.Fatal("expected existing credentials to be reused and envFrom reloaded")
			}
			var dep appsv1.Deployment
			if err := yaml.UnmarshalStrict([]byte(readOutput(t, dir, "server.yaml")), &dep); err != nil {
				t.Fatal(err)
			}
			c := dep.Spec.Template.Spec.Containers[0]
			if c.Image != tc.image || string(c.ImagePullPolicy) != tc.policy {
				t.Errorf("server image %s, pull policy %s", c.Image, c.ImagePullPolicy)
			}
			var dex appsv1.Deployment
			if err := yaml.UnmarshalStrict([]byte(readOutput(t, dir, "dex.yaml")), &dex); err != nil {
				t.Fatal(err)
			}
			if dex.Spec.Template.Annotations["slipway.io/dex-ui"] == "" {
				t.Fatal("Dex must refresh its mounted templates on UI changes")
			}
			dashboard := strings.Replace(tc.url, "://api.", "://slipway.", 1)
			ui := readOutput(t, dir, "dex-ui.yaml")
			if !strings.Contains(ui, `href="`+dashboard+`/auth/login"`) || !strings.Contains(ui, `href="`+dashboard+`/login"`) {
				t.Fatal("Dex recovery links must use the installed dashboard")
			}
			var ingress networkingv1.Ingress
			if err := yaml.UnmarshalStrict([]byte(readOutput(t, dir, "ingress.yaml")), &ingress); err != nil {
				t.Fatal(err)
			}
			backends := map[string]string{}
			for _, rule := range ingress.Spec.Rules {
				for _, p := range rule.HTTP.Paths {
					backends[rule.Host+p.Path] = p.Backend.Service.Name
				}
			}
			if tc.name == "bundled" {
				if _, err := os.Stat(filepath.Join(dir, "probes")); !os.IsNotExist(err) {
					t.Fatal("the container supervisor checks localhost routes separately")
				}
				if backends["localhost/"] != "slipway-server" || backends["localhost/dex"] != "slipway-dex" || len(ingress.Spec.TLS) != 0 {
					t.Errorf("unexpected local routes: %v", backends)
				}
				if got := readOutput(t, dir, "imports"); got != "-n k8s.io images import install.sh\n" {
					t.Errorf("unexpected import: %q", got)
				}
			} else {
				if backends["dex.apps.example.com/"] != "slipway-dex" || len(ingress.Spec.TLS) != 1 ||
					strings.Join(ingress.Spec.TLS[0].Hosts, ",") != "api.apps.example.com,slipway.apps.example.com,dex.apps.example.com" {
					t.Errorf("unexpected HTTPS routes: %v, TLS: %v", backends, ingress.Spec.TLS)
				}
				if got := readOutput(t, dir, "probes"); got != strings.Repeat(tc.url+"/auth/status\n", 2)+"https://dex.apps.example.com/.well-known/openid-configuration\n" {
					t.Errorf("expected a read-only retry after HTTP 503 followed by Dex discovery, got %q", got)
				}
			}
		})
	}
}

func TestInstallerRejectsStaleDex(t *testing.T) {
	cmd, dir := installerCommand(t, "--domain", "apps.example.com")
	if err := os.WriteFile(filepath.Join(dir, "stale"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	out, err := cmd.CombinedOutput()
	if err == nil || strings.Contains(string(out), "Slipway is up") || !strings.Contains(string(out), "ingress not ready") {
		t.Fatalf("expected a bounded failure for the wrong issuer: %s", out)
	}
}

func TestInstallerFailsOnSecretReadError(t *testing.T) {
	cmd, dir := installerCommand(t, "--local")
	if err := os.WriteFile(filepath.Join(dir, "deny"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), "denied") {
		t.Fatalf("expected a failed secret read to stop the installer: %s", out)
	}
	if _, err := os.Stat(filepath.Join(dir, "secrets")); !os.IsNotExist(err) {
		t.Fatal("installer must not rotate credentials after a failed read")
	}
}

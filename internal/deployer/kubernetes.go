package deployer

import (
	"context"
	"fmt"
	"strconv"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	"sigs.k8s.io/yaml"

	"github.com/cuixiaojun001/slipway/internal/api"
	"github.com/cuixiaojun001/slipway/internal/deploy"
	"github.com/cuixiaojun001/slipway/internal/naming"
	"github.com/cuixiaojun001/slipway/internal/store"
)

var applicationGVR = schema.GroupVersionResource{Group: "core.oam.dev", Version: "v1beta1", Resource: "applications"}

const fieldManager = "slipway"

type Kube struct {
	client  kubernetes.Interface
	dynamic dynamic.Interface
}

// NewKube uses the in-cluster config, falling back to the local kubeconfig for development.
func NewKube() (*Kube, error) {
	cfg, err := rest.InClusterConfig()
	if err != nil {
		loading := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(clientcmd.NewDefaultClientConfigLoadingRules(), &clientcmd.ConfigOverrides{})
		cfg, err = loading.ClientConfig()
		if err != nil {
			return nil, fmt.Errorf("kubeconfig: %w", err)
		}
	}
	client, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return nil, err
	}
	dyn, err := dynamic.NewForConfig(cfg)
	if err != nil {
		return nil, err
	}
	return &Kube{client: client, dynamic: dyn}, nil
}

// Kubernetes exposes the client set for other platform components such as Dex management.
func (k *Kube) Kubernetes() kubernetes.Interface { return k.client }

func (k *Kube) EnsureNamespace(ctx context.Context, name string) error {
	if _, err := k.client.CoreV1().Namespaces().Get(ctx, name, metav1.GetOptions{}); err == nil || !apierrors.IsNotFound(err) {
		return err
	}
	_, err := k.client.CoreV1().Namespaces().Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: name}}, metav1.CreateOptions{})
	return err
}

// EnsureEnvSecret materialises the project's env Secret from its bindings and returns the keys.
// Literal bindings are copied as they are; service bindings copy every key of the referenced Secret.
func (k *Kube) EnsureEnvSecret(ctx context.Context, projectID int64, st *store.Store, preservePending bool) ([]string, error) {
	ns := naming.Namespace(projectID)
	if err := k.EnsureNamespace(ctx, ns); err != nil {
		return nil, err
	}
	load := st.ListEnvBindings
	if preservePending {
		load = st.AppliedEnvBindings
	}
	bindings, err := load(ctx, projectID)
	if err != nil {
		return nil, err
	}
	data := map[string][]byte{}
	var keys []string
	for _, b := range bindings {
		switch b.Source {
		case store.BindingLiteral:
			data[b.Key] = []byte(b.Value)
			keys = append(keys, b.Key)
		case store.BindingService:
			src, err := k.client.CoreV1().Secrets(ns).Get(ctx, b.Value, metav1.GetOptions{})
			if err != nil {
				return nil, fmt.Errorf("read secret %s: %w", b.Value, err)
			}
			for key, v := range src.Data {
				data[key] = v
				keys = append(keys, key)
			}
		}
	}
	if len(data) == 0 {
		return nil, nil
	}
	name := naming.EnvSecretName(projectID)
	secret := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns}, Type: corev1.SecretTypeOpaque, Data: data}
	if _, err := k.client.CoreV1().Secrets(ns).Get(ctx, name, metav1.GetOptions{}); apierrors.IsNotFound(err) {
		_, err = k.client.CoreV1().Secrets(ns).Create(ctx, secret, metav1.CreateOptions{})
		return keys, err
	} else if err != nil {
		return nil, err
	}
	_, err = k.client.CoreV1().Secrets(ns).Update(ctx, secret, metav1.UpdateOptions{})
	return keys, err
}

// EnsureIngress creates or updates the Ingress that routes host to the component's Service.
func (k *Kube) EnsureIngress(ctx context.Context, ns, host, service string, port int, ingressClass string, tls bool) error {
	pathType := networkingv1.PathTypePrefix
	ing := &networkingv1.Ingress{
		ObjectMeta: metav1.ObjectMeta{Name: service, Namespace: ns},
		Spec: networkingv1.IngressSpec{
			Rules: []networkingv1.IngressRule{{
				Host: host,
				IngressRuleValue: networkingv1.IngressRuleValue{
					HTTP: &networkingv1.HTTPIngressRuleValue{
						Paths: []networkingv1.HTTPIngressPath{{
							Path:     "/",
							PathType: &pathType,
							Backend: networkingv1.IngressBackend{
								Service: &networkingv1.IngressServiceBackend{
									Name: service,
									Port: networkingv1.ServiceBackendPort{Number: int32(port)},
								},
							},
						}},
					},
				},
			}},
		},
	}
	if ingressClass != "" {
		ing.Spec.IngressClassName = &ingressClass
	}
	if tls {
		// The installer sets up this cluster-issuer; cert-manager fills in the certificate.
		ing.Annotations = map[string]string{"cert-manager.io/cluster-issuer": "letsencrypt-prod"}
		ing.Spec.TLS = []networkingv1.IngressTLS{{Hosts: []string{host}, SecretName: host + "-tls"}}
	}
	client := k.client.NetworkingV1().Ingresses(ns)
	if _, err := client.Get(ctx, service, metav1.GetOptions{}); apierrors.IsNotFound(err) {
		_, err = client.Create(ctx, ing, metav1.CreateOptions{})
		return err
	} else if err != nil {
		return err
	}
	_, err := client.Update(ctx, ing, metav1.UpdateOptions{})
	return err
}

// ApplyApplication server-side-applies the Application manifest into ns.
func (k *Kube) ApplyApplication(ctx context.Context, ns string, manifest []byte) error {
	if err := k.EnsureNamespace(ctx, ns); err != nil {
		return err
	}
	obj := &unstructured.Unstructured{}
	if err := yaml.Unmarshal(manifest, &obj.Object); err != nil {
		return fmt.Errorf("decode application: %w", err)
	}
	obj.SetNamespace(ns)
	_, err := k.dynamic.Resource(applicationGVR).Namespace(ns).Apply(ctx, obj.GetName(), obj, metav1.ApplyOptions{FieldManager: fieldManager, Force: true})
	return err
}

// WaitForApplication polls the KubeVela Application until it reports running.
func (k *Kube) WaitForApplication(ctx context.Context, ns, name string, timeout time.Duration, logs *api.LogBuffer) error {
	deadline := time.Now().Add(timeout)
	last := ""
	for time.Now().Before(deadline) {
		obj, err := k.dynamic.Resource(applicationGVR).Namespace(ns).Get(ctx, name, metav1.GetOptions{})
		if err == nil {
			status, _, _ := unstructured.NestedString(obj.Object, "status", "status")
			if status != last {
				logs.Printf("application status: %s", status)
				last = status
			}
			switch status {
			case "running":
				return nil
			case "unhealthy":
				return fmt.Errorf("application is unhealthy: %s", readyMessage(obj))
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(3 * time.Second):
		}
	}
	return fmt.Errorf("timed out waiting for application %s/%s (last status %q)", ns, name, last)
}

func readyMessage(obj *unstructured.Unstructured) string {
	conditions, _, _ := unstructured.NestedSlice(obj.Object, "status", "conditions")
	for _, c := range conditions {
		cond, _ := c.(map[string]any)
		if cond["type"] == "Ready" {
			msg, _ := cond["message"].(string)
			reason, _ := cond["reason"].(string)
			return fmt.Sprintf("%s: %s", reason, msg)
		}
	}
	return "Ready condition missing"
}

// A healthy previous revision must not clear pending settings or release Secrets
// while KubeVela is still reconciling the requested pod template.
func rolloutReady(dep *appsv1.Deployment, deploymentID int64) bool {
	if dep.Spec.Replicas == nil || dep.Spec.Template.Annotations[deploy.DeploymentIDAnnotation] != strconv.FormatInt(deploymentID, 10) {
		return false
	}
	desired := *dep.Spec.Replicas
	return desired > 0 && dep.Status.ObservedGeneration >= dep.Generation &&
		dep.Status.Replicas == desired && dep.Status.UpdatedReplicas == desired &&
		dep.Status.AvailableReplicas == desired
}

// WaitForRollout waits for the exact requested deployment, even on a same-image redeploy.
func (k *Kube) WaitForRollout(ctx context.Context, ns, name string, deploymentID int64, timeout time.Duration) error {
	poll, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for {
		dep, err := k.client.AppsV1().Deployments(ns).Get(poll, name, metav1.GetOptions{})
		if err == nil && rolloutReady(dep, deploymentID) {
			return nil
		}
		select {
		case <-poll.Done():
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("timed out waiting for rollout %d of %s/%s", deploymentID, ns, name)
		case <-time.After(3 * time.Second):
		}
	}
}

// DeleteProject removes the Application and then the namespace, which cascades every
// resource the project owns. Missing objects are fine.
func (k *Kube) DeleteProject(ctx context.Context, projectID int64, projectName string) error {
	ns := naming.Namespace(projectID)
	err := k.dynamic.Resource(applicationGVR).Namespace(ns).Delete(ctx, naming.AppName(projectName), metav1.DeleteOptions{})
	if err != nil && !apierrors.IsNotFound(err) {
		return err
	}
	err = k.client.CoreV1().Namespaces().Delete(ctx, ns, metav1.DeleteOptions{})
	if err != nil && !apierrors.IsNotFound(err) {
		return err
	}
	return nil
}

// WaitForEndpoints blocks until the component's Service has a ready endpoint, which is
// what the Ingress routes to. Kubernetes 1.33+ only populates EndpointSlices.
func (k *Kube) WaitForEndpoints(ctx context.Context, ns, service string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	lastErr := fmt.Errorf("no endpointslices for service %s/%s yet", ns, service)
	for time.Now().Before(deadline) {
		slices, err := k.client.DiscoveryV1().EndpointSlices(ns).List(ctx, metav1.ListOptions{
			LabelSelector: "kubernetes.io/service-name=" + service,
		})
		if err != nil {
			lastErr = err
		} else {
			for _, s := range slices.Items {
				for _, e := range s.Endpoints {
					if e.Conditions.Ready != nil && *e.Conditions.Ready && len(e.Addresses) > 0 {
						return nil
					}
				}
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(3 * time.Second):
		}
	}
	return fmt.Errorf("timed out waiting for endpoints of service %s/%s: %w", ns, service, lastErr)
}

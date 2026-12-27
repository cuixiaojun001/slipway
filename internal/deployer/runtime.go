package deployer

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/cuixiaojun001/slipway/internal/naming"
	"github.com/cuixiaojun001/slipway/internal/store"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const runtimeOwner = "slipway.io/runtime-project"
const extraIngress = "slipway-custom-domains"

var secretRefPattern = regexp.MustCompile("^sw-secret-[a-f0-9]{32}$")

// Only references to project-owned immutable Secrets can be reused by a draft.
func (d *Deployer) WriteRuntimeSecret(ctx context.Context, id int64, v store.RuntimeSecret, values map[string]string) (string, error) {
	ns := naming.Namespace(id)
	if err := d.kube.EnsureNamespace(ctx, ns); err != nil {
		return "", err
	}
	client := d.kube.client.CoreV1().Secrets(ns)
	data := make(map[string][]byte, len(v.Keys))
	if v.Ref != "" {
		if !secretRefPattern.MatchString(v.Ref) {
			return "", errors.New("invalid secret reference")
		}
		prior, err := client.Get(ctx, v.Ref, metav1.GetOptions{})
		if err != nil || prior.Labels[runtimeOwner] != ns {
			return "", errors.New("secret reference unavailable")
		}
		for _, k := range v.Keys {
			if value, exists := prior.Data[k]; exists {
				data[k] = value
			}
		}
	}
	for _, k := range v.Keys {
		if value, written := values[k]; written {
			data[k] = []byte(value)
		}
		if _, exists := data[k]; !exists {
			return "", errors.New("missing secret key")
		}
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return "", err
	}
	name := "sw-secret-" + hex.EncodeToString(nonce[:])
	immutable := true
	_, err := client.Create(ctx, &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns, Labels: map[string]string{runtimeOwner: ns}}, Type: corev1.SecretTypeOpaque, Data: data, Immutable: &immutable}, metav1.CreateOptions{})
	if err != nil {
		return "", errors.New("create runtime secret failed")
	}
	return name, nil
}
func (d *Deployer) DeleteRuntimeSecret(ctx context.Context, id int64, ref string) error {
	if !secretRefPattern.MatchString(ref) {
		return errors.New("invalid secret reference")
	}
	ns := naming.Namespace(id)
	client := d.kube.client.CoreV1().Secrets(ns)
	old, err := client.Get(ctx, ref, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return nil
	}
	if err != nil || old.Labels[runtimeOwner] != ns {
		return errors.New("secret reference unavailable")
	}
	return client.Delete(ctx, ref, metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &old.UID}})
}

func (d *Deployer) CheckRuntimeClaims(ctx context.Context, id int64, claims []store.RuntimeClaim, replicas int) error {
	return d.kube.runtimeClaims(ctx, naming.Namespace(id), claims, replicas, false)
}

// Claims outlive mounts. Deleting the project namespace is the only automatic
// operation that removes a PVC.
func (k *Kube) runtimeClaims(ctx context.Context, ns string, claims []store.RuntimeClaim, replicas int, create bool) error {
	client := k.client.CoreV1().PersistentVolumeClaims(ns)
	for i, c := range claims {
		existing, err := client.Get(ctx, c.Name, metav1.GetOptions{})
		if err != nil && !apierrors.IsNotFound(err) {
			return fmt.Errorf("read persistent volume claim: %w", err)
		}
		if err == nil {
			if existing.DeletionTimestamp != nil || existing.Spec.VolumeMode != nil && *existing.Spec.VolumeMode == corev1.PersistentVolumeBlock {
				return fmt.Errorf("claim %q is not an available filesystem", c.Name)
			}
			if replicas > 1 && slices.Contains(existing.Spec.AccessModes, corev1.ReadWriteOncePod) {
				return fmt.Errorf("claim %q only supports one replica", c.Name)
			}
		}
		if c.Existing {
			if err != nil {
				return fmt.Errorf("claim %q does not exist in this project", c.Name)
			}
			claims[i].SinglePod = slices.Contains(existing.Spec.AccessModes, corev1.ReadWriteOncePod)
			continue
		}
		mode := corev1.PersistentVolumeAccessMode(c.Mode)
		size := resource.MustParse(fmt.Sprintf("%dGi", c.SizeGi))
		if err == nil {
			spec := existing.Spec
			if existing.Labels[runtimeOwner] != ns || !slices.Contains(spec.AccessModes, mode) || size.Cmp(spec.Resources.Requests[corev1.ResourceStorage]) != 0 || c.Class != "" && (spec.StorageClassName == nil || *spec.StorageClassName != c.Class) {
				return fmt.Errorf("claim %q already exists, mount it as an existing volume or choose a new name", c.Name)
			}
			continue
		}
		if !create {
			continue
		}
		pvc := &corev1.PersistentVolumeClaim{ObjectMeta: metav1.ObjectMeta{Name: c.Name, Namespace: ns, Labels: map[string]string{runtimeOwner: ns}}, Spec: corev1.PersistentVolumeClaimSpec{
			AccessModes: []corev1.PersistentVolumeAccessMode{mode},
			Resources:   corev1.VolumeResourceRequirements{Requests: corev1.ResourceList{corev1.ResourceStorage: size}},
		}}
		if c.Class != "" {
			pvc.Spec.StorageClassName = &c.Class
		}
		if _, err := client.Create(ctx, pvc, metav1.CreateOptions{}); err != nil {
			return fmt.Errorf("create claim %q: %w", c.Name, err)
		}
	}
	return nil
}

func (d *Deployer) ensureAdditionalIngress(ctx context.Context, ns string, domains []string) error {
	ingresses := d.kube.client.NetworkingV1()
	client := ingresses.Ingresses(ns)
	old, err := client.Get(ctx, extraIngress, metav1.GetOptions{})
	if err != nil && !apierrors.IsNotFound(err) {
		return err
	}
	present := err == nil
	if present && old.Labels[runtimeOwner] != ns {
		return errors.New("custom ingress is not managed by this project")
	}
	if len(domains) == 0 {
		if !present {
			return nil
		}
		return client.Delete(ctx, extraIngress, metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &old.UID}})
	}
	if err := d.checkRuntimeHosts(ctx, ns, domains); err != nil {
		return err
	}
	main, err := client.Get(ctx, "main", metav1.GetOptions{})
	if err != nil {
		return err
	}
	if len(main.Spec.Rules) != 1 {
		return errors.New("main ingress rule unavailable")
	}
	item := &networkingv1.Ingress{ObjectMeta: metav1.ObjectMeta{Name: extraIngress, Namespace: ns, Labels: map[string]string{runtimeOwner: ns}}, Spec: networkingv1.IngressSpec{IngressClassName: main.Spec.IngressClassName}}
	for _, host := range domains {
		rule := main.Spec.Rules[0]
		rule.Host = host
		item.Spec.Rules = append(item.Spec.Rules, rule)
	}
	if d.cfg.TLS {
		item.Annotations = map[string]string{"cert-manager.io/cluster-issuer": "letsencrypt-prod"}
		item.Spec.TLS = []networkingv1.IngressTLS{{Hosts: domains, SecretName: "slipway-custom-tls"}}
	}
	if present {
		item.ResourceVersion = old.ResourceVersion
		_, err = client.Update(ctx, item, metav1.UpdateOptions{})
	} else {
		_, err = client.Create(ctx, item, metav1.CreateOptions{})
	}
	return err
}

func (d *Deployer) CheckRuntimeHosts(ctx context.Context, id int64, hosts []string) error {
	return d.checkRuntimeHosts(ctx, naming.Namespace(id), hosts)
}

func (d *Deployer) checkRuntimeHosts(ctx context.Context, ns string, domains []string) error {
	ingresses := d.kube.client.NetworkingV1()
	// Other cluster services may have routes that are absent from the project database.
	all, err := ingresses.Ingresses("").List(ctx, metav1.ListOptions{})
	if err != nil {
		return err
	}
	for _, route := range all.Items {
		if route.Namespace == ns && route.Name == extraIngress && route.Labels[runtimeOwner] == ns {
			continue
		}
		for _, rule := range route.Spec.Rules {
			h := strings.ToLower(rule.Host)
			for _, alias := range domains {
				if alias == h || strings.HasPrefix(h, "*.") && strings.HasSuffix(alias, h[1:]) {
					return store.ErrDomainTaken
				}
			}
		}
	}

	return nil
}

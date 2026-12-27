package api

import (
	"errors"
	"net"
	"net/url"
	"path"
	"slices"
	"sort"
	"strings"

	"github.com/cuixiaojun001/slipway/internal/store"
	"k8s.io/apimachinery/pkg/util/validation"
)

func validMetadataKey(k string) bool {
	if len(validation.IsQualifiedName(k)) != 0 {
		return false
	}
	// Keep controller-specific labels and webhook annotations outside user control.
	if prefix, _, found := strings.Cut(k, "/"); found {
		return prefix == "user.slipway.io"
	}
	return !slices.Contains([]string{"app", "controller-revision-hash", "pod-template-hash", "pod-template-generation", "component", "release", "service", "slipway"}, k)
}

func validateRuntime(c *store.RuntimeConfig, cfg Config) error {
	if c.Port < 0 || c.Port > 65535 || c.Replicas < 1 || c.Replicas > 100 || c.CPU < 0 || c.CPU > 64000 || c.Memory < 0 || c.Memory > 262144 {
		return errors.New("Invalid runtime limits.")
	}
	if p := c.Probe; p != nil {
		if !strings.HasPrefix(p.Path, "/") || strings.HasPrefix(p.Path, "//") || len(p.Path) > 256 || strings.ContainsAny(p.Path, "\r\n?#") || p.Period < 1 || p.Period > 300 || p.Failures < 1 || p.Failures > 100 {
			return errors.New("Invalid startup probe.")
		}
	}
	if len(c.Annotations)+len(c.Labels) > 100 || len(c.Domains) > 32 || len(c.ConfigMaps)+len(c.Claims)+len(c.Secrets) > 64 {
		return errors.New("Too many runtime resources.")
	}
	for k, v := range c.Labels {
		if !validMetadataKey(k) || len(validation.IsValidLabelValue(v)) != 0 {
			return errors.New("Invalid label or protected key.")
		}
	}
	for k, v := range c.Annotations {
		if !validMetadataKey(k) || len(v) > 1024 {
			return errors.New("Invalid annotation or protected key.")
		}
	}
	base := strings.TrimSuffix(strings.ToLower(cfg.BaseDomain), ".")
	public, _ := url.Parse(cfg.PublicURL)
	seen := map[string]bool{}
	for i, h := range c.Domains {
		h = strings.ToLower(strings.TrimSpace(h))
		c.Domains[i] = h
		if seen[h] || !strings.Contains(h, ".") || len(validation.IsDNS1123Subdomain(h)) != 0 || net.ParseIP(h) != nil || len(h) > 249 {
			return errors.New("Invalid or duplicate domain.")
		}
		for _, part := range strings.Split(h, ".") {
			if len(validation.IsDNS1123Label(part)) != 0 {
				return errors.New("Invalid or duplicate domain.")
			}
		}
		if h == base || strings.HasSuffix(h, "."+base) || (public != nil && strings.EqualFold(h, public.Hostname())) {
			return errors.New("This domain is reserved by the platform.")
		}
		seen[h] = true
	}
	paths, names := map[string]bool{}, map[string]bool{}
	mount := func(name, dir string) error {
		// The storage trait prepends "configmap-" to native volume names.
		if len(name) > 53 || len(validation.IsDNS1123Label(name)) != 0 || names[name] || strings.HasPrefix(name, "sw-secret-") {
			return errors.New("Invalid or duplicate volume name.")
		}
		if dir == "/" || !path.IsAbs(dir) || path.Clean(dir) != dir || paths[dir] || strings.ContainsAny(dir, "\r\n\x00") || len(dir) > 512 {
			return errors.New("Use a unique absolute mount directory.")
		}
		names[name], paths[dir] = true, true
		return nil
	}
	for _, m := range c.ConfigMaps {
		if err := mount(m.Name, m.Path); err != nil {
			return err
		}
		if len(m.Data) == 0 {
			return errors.New("Provide at least one file.")
		}
		for k := range m.Data {
			if len(validation.IsConfigMapKey(k)) != 0 {
				return errors.New("Invalid file key.")
			}
		}
	}
	for _, v := range c.Secrets {
		if err := mount(v.Name, v.Path); err != nil {
			return err
		}
		if len(v.Keys) == 0 {
			return errors.New("Provide at least one secret key.")
		}
		sort.Strings(v.Keys)
		for i, k := range v.Keys {
			if len(validation.IsConfigMapKey(k)) != 0 || i > 0 && v.Keys[i-1] == k {
				return errors.New("Invalid or duplicate secret key.")
			}
		}
	}
	for i, v := range c.Claims {
		c.Claims[i].SinglePod = false
		if err := mount(v.Name, v.Path); err != nil {
			return err
		}
		if v.Existing {
			if v.SizeGi != 0 || v.Class != "" || v.Mode != "" {
				return errors.New("An existing claim cannot be reconfigured.")
			}
			continue
		}
		if v.SizeGi < 1 || v.SizeGi > 1024 || !slices.Contains([]string{"ReadWriteOnce", "ReadOnlyMany", "ReadWriteMany", "ReadWriteOncePod"}, v.Mode) || (v.Class != "" && len(validation.IsDNS1123Subdomain(v.Class)) > 0) {
			return errors.New("Invalid persistent volume settings.")
		}
		if v.Mode == "ReadWriteOncePod" && c.Replicas > 1 {
			return errors.New("ReadWriteOncePod requires one replica.")
		}
	}
	return nil
}

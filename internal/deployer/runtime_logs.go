package deployer

import (
	"context"
	"fmt"
	"io"
	"slices"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/cuixiaojun001/slipway/internal/api"
	"github.com/cuixiaojun001/slipway/internal/deploy"
	"github.com/cuixiaojun001/slipway/internal/naming"
)

// RuntimeLogs restricts the pod choice to endpoints of this project's app Service.
// A rolling update may replace the selected pod between refreshes.
func (d *Deployer) RuntimeLogs(ctx context.Context, projectID int64, selected string) (api.RuntimeLogs, error) {
	ns := naming.Namespace(projectID)
	endpoints, err := d.kube.client.DiscoveryV1().EndpointSlices(ns).List(ctx, metav1.ListOptions{
		LabelSelector: "kubernetes.io/service-name=" + deploy.ComponentName,
	})
	if err != nil {
		return api.RuntimeLogs{}, fmt.Errorf("list app endpoints: %w", err)
	}

	result := api.RuntimeLogs{Pods: []string{}}
	for _, slice := range endpoints.Items {
		for _, endpoint := range slice.Endpoints {
			ref := endpoint.TargetRef
			if ref == nil || ref.Kind != "Pod" || ref.Name == "" || (ref.Namespace != "" && ref.Namespace != ns) {
				continue
			}
			if c := endpoint.Conditions; (c.Ready != nil && !*c.Ready) || (c.Terminating != nil && *c.Terminating) {
				continue
			}
			result.Pods = append(result.Pods, ref.Name)
		}
	}
	if len(result.Pods) == 0 {
		return result, nil
	}
	slices.Sort(result.Pods)
	result.Pods = slices.Compact(result.Pods)
	result.Pod = result.Pods[0]
	if slices.Contains(result.Pods, selected) {
		result.Pod = selected
	}

	const maxBytes = 128 << 10
	stream, err := d.kube.client.CoreV1().Pods(ns).GetLogs(result.Pod, &corev1.PodLogOptions{
		Container: deploy.ComponentName, Timestamps: true, TailLines: new(int64(200)), LimitBytes: new(int64(maxBytes)),
	}).Stream(ctx)
	if err != nil {
		return api.RuntimeLogs{}, fmt.Errorf("open app logs: %w", err)
	}
	defer stream.Close()
	data, err := io.ReadAll(io.LimitReader(stream, maxBytes))
	if err != nil {
		return api.RuntimeLogs{}, fmt.Errorf("read app logs: %w", err)
	}
	result.Text = string(data)
	return result, nil
}

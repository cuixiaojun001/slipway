package deployer

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

func TestRuntimeLogs(t *testing.T) {
	const endpoints = "/apis/discovery.k8s.io/v1/namespaces/prj-7/endpointslices"
	const pods = "/api/v1/namespaces/prj-7/pods/"
	for _, tc := range []struct {
		name, selected, want string
	}{
		{"default", "", "main-a"},
		{"selected", "main-b", "main-b"},
		{"unknown", "postgres-0", "main-a"},
		{"empty", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				q := r.URL.Query()
				switch r.URL.Path {
				case endpoints:
					if q.Get("labelSelector") != "kubernetes.io/service-name=main" {
						t.Errorf("unexpected selector: %s", q)
					}
					w.Header().Set("Content-Type", "application/json")
					if tc.want == "" {
						fmt.Fprint(w, `{"items":[]}`)
						return
					}
					fmt.Fprint(w, `{"items":[{"endpoints":[
						{"targetRef":{"kind":"Pod","name":"main-b","namespace":"prj-7"}},
						{"targetRef":{"kind":"Pod","name":"main-a"}},
						{"targetRef":{"kind":"Pod","name":"main-a"}},
						{"targetRef":{"kind":"Pod","name":"foreign","namespace":"prj-8"}},
						{"targetRef":{"kind":"Pod","name":"pending"},"conditions":{"ready":false}},
						{"targetRef":{"kind":"Pod","name":"old"},"conditions":{"terminating":true}},
						{"targetRef":{"kind":"Service","name":"other"}},{}
					]}]}`)
				case pods + tc.want + "/log":
					if tc.want == "" || q.Get("container") != "main" || q.Get("tailLines") != "200" ||
						q.Get("limitBytes") != "131072" || q.Get("timestamps") != "true" {
						t.Errorf("unexpected log request: %v", r.URL)
					}
					fmt.Fprint(w, strings.Repeat("x", 150000))
				default:
					t.Errorf("unexpected request: %v", r.URL)
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			client, err := kubernetes.NewForConfig(&rest.Config{Host: server.URL})
			if err != nil {
				t.Fatal(err)
			}
			d := New(Config{}, nil, &Kube{client: client})
			got, err := d.RuntimeLogs(t.Context(), 7, tc.selected)
			if err != nil {
				t.Fatal(err)
			}
			if got.Pod != tc.want {
				t.Fatalf("selected %q, want %q", got.Pod, tc.want)
			}
			if tc.want == "" {
				if len(got.Pods) != 0 || got.Text != "" {
					t.Fatalf("expected empty snapshot, got %v", got.Pods)
				}
			} else if !slices.Equal(got.Pods, []string{"main-a", "main-b"}) || len(got.Text) != 128<<10 {
				t.Fatalf("pods %v, bytes %d", got.Pods, len(got.Text))
			}
		})
	}
}

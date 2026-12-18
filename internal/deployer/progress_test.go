package deployer

import (
	"strings"
	"testing"
)

func TestCleanProgressDropsNoise(t *testing.T) {
	var out strings.Builder
	w := cleanProgress{out: &out}
	input := "#5 sha256:abc 0B / 55.71MB 0.2s\n#10 26.56 done something\n#12 19.88 retrying in 1s\n#12 exporting layers 9.9s done\n#12 pushing layers 0.4s done\n#13 DONE 1.0s\nerror: failed to push\n"
	if n, err := w.Write([]byte(input)); err != nil || n != len(input) {
		t.Fatalf("Write = %d, %v", n, err)
	}
	got := out.String()
	for _, want := range []string{"#10 26.56 done something", "#13 DONE 1.0s", "error: failed to push"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	for _, drop := range []string{"sha256:", "retrying", "exporting", "pushing"} {
		if strings.Contains(got, drop) {
			t.Errorf("noise %q survived in:\n%s", drop, got)
		}
	}
}

package intake

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func tarGZ(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

func zipBytes(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	zw.Close()
	return buf.Bytes()
}

func TestExtractTarGZ(t *testing.T) {
	dest := t.TempDir()
	raw := tarGZ(t, map[string]string{"package.json": `{"dependencies":{"next":"15"}}`, "src/app.tsx": "x"})
	if err := Extract(bytes.NewReader(raw), "app.tar.gz", dest); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(dest, "package.json")); err != nil || !strings.Contains(string(b), "next") {
		t.Fatalf("package.json not extracted: %v %s", err, b)
	}
}

func TestExtractZipWithWrappedRoot(t *testing.T) {
	dest := t.TempDir()
	raw := zipBytes(t, map[string]string{"my-app/package.json": `{"scripts":{"build":"vite build"}}`, "my-app/src/main.ts": "x"})
	if err := Extract(bytes.NewReader(raw), "export.zip", dest); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dest, "my-app", "package.json")); err != nil {
		t.Fatalf("zip not extracted: %v", err)
	}
	if err := Normalize(dest); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dest, "package.json")); err != nil {
		t.Fatalf("Normalize did not lift the wrapped root: %v", err)
	}
}

func TestExtractKeepsPathsInsideDest(t *testing.T) {
	cases := map[string]struct {
		data []byte
		ext  string
	}{
		"tar": {tarGZ(t, map[string]string{"../evil.txt": "x", "/abs.txt": "y", "ok/../../evil2.txt": "z"}), ".tar.gz"},
		"zip": {zipBytes(t, map[string]string{"../evil.txt": "x", "/abs.txt": "y", "ok/../../evil2.txt": "z"}), ".zip"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			base := t.TempDir()
			dest := filepath.Join(base, "in")
			if err := os.MkdirAll(dest, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := Extract(bytes.NewReader(tc.data), "a"+tc.ext, dest); err != nil {
				t.Fatal(err)
			}
			for _, p := range []string{"evil.txt", "abs.txt", "evil2.txt"} {
				if _, err := os.Stat(filepath.Join(dest, p)); err != nil {
					t.Errorf("expected %q to be rewritten inside dest: %v", p, err)
				}
			}
			if _, err := os.Stat(filepath.Join(base, "evil.txt")); err == nil {
				t.Errorf("../evil.txt escaped dest")
			}
		})
	}
}

func TestRepoFullName(t *testing.T) {
	cases := map[string]string{
		"https://github.com/octocat/Spoon-Knife":         "octocat/Spoon-Knife",
		"https://github.com/octocat/Spoon-Knife.git":     "octocat/Spoon-Knife",
		"https://github.com/octocat/Spoon-Knife/tree/gh": "octocat/Spoon-Knife",
		"https://gitlab.com/octocat/Spoon-Knife":         "",
		"https://github.com/octocat":                     "",
	}
	for in, want := range cases {
		if got := RepoFullName(in); got != want {
			t.Errorf("RepoFullName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestValidateGitURL(t *testing.T) {
	for _, ok := range []string{"https://github.com/oam-dev/kubevela.git", "http://git.local/team/app.git"} {
		if err := ValidateGitURL(ok); err != nil {
			t.Errorf("ValidateGitURL(%q) = %v", ok, err)
		}
	}
	for _, bad := range []string{"", "git@github.com:oam-dev/kubevela.git", "file:///etc", "ftp://x/y"} {
		if err := ValidateGitURL(bad); err == nil {
			t.Errorf("ValidateGitURL(%q) accepted", bad)
		}
	}
}

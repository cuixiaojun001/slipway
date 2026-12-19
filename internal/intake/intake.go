package intake

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// MaxFileSize caps a single extracted file; archives are capped by the HTTP layer.
const MaxFileSize = 512 << 20

// Extract unpacks a tar.gz or zip archive into dest, which must exist and be empty.
func Extract(r io.Reader, filename string, dest string) error {
	br := newPeekReader(r)
	head, err := br.Peek(4)
	if err != nil {
		return fmt.Errorf("read archive: %w", err)
	}
	switch {
	case head[0] == 0x1f && head[1] == 0x8b:
		return fromTarGZ(br, dest)
	case bytes.Equal(head, []byte("PK\x03\x04")):
		return fromZip(br, dest)
	case strings.HasSuffix(strings.ToLower(filename), ".zip"):
		return fromZip(br, dest)
	case strings.HasSuffix(strings.ToLower(filename), ".tgz") || strings.HasSuffix(strings.ToLower(filename), ".tar.gz"):
		return fromTarGZ(br, dest)
	}
	return fmt.Errorf("unsupported archive %q: expected .tar.gz or .zip", filename)
}

func newPeekReader(r io.Reader) *peekReader { return &peekReader{r: r} }

type peekReader struct {
	r    io.Reader
	head []byte
}

func (p *peekReader) Peek(n int) ([]byte, error) {
	for len(p.head) < n {
		buf := make([]byte, n-len(p.head))
		m, err := p.r.Read(buf)
		p.head = append(p.head, buf[:m]...)
		if err != nil {
			return p.head, err
		}
	}
	return p.head[:n], nil
}

func (p *peekReader) Read(b []byte) (int, error) {
	if len(p.head) > 0 {
		n := copy(b, p.head)
		p.head = p.head[n:]
		return n, nil
	}
	return p.r.Read(b)
}

func fromTarGZ(r io.Reader, dest string) error {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return fmt.Errorf("gzip: %w", err)
	}
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("tar: %w", err)
		}
		target, err := secureJoin(dest, hdr.Name)
		if err != nil {
			return err
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := writeLimited(target, io.LimitReader(tr, MaxFileSize), os.FileMode(hdr.Mode&0o755)); err != nil {
				return err
			}
		}
	}
}

func fromZip(r io.Reader, dest string) error {
	// zip needs ReaderAt; archives are bounded by the HTTP layer so buffering is acceptable.
	data, err := io.ReadAll(io.LimitReader(r, MaxFileSize))
	if err != nil {
		return fmt.Errorf("read zip: %w", err)
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return fmt.Errorf("zip: %w", err)
	}
	for _, f := range zr.File {
		target, err := secureJoin(dest, f.Name)
		if err != nil {
			return err
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		err = writeLimited(target, io.LimitReader(rc, MaxFileSize), f.Mode())
		rc.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

// secureJoin maps an archive path under dest, neutralising absolute paths and "..".
func secureJoin(dest, name string) (string, error) {
	clean := filepath.Clean("/" + strings.ReplaceAll(name, "\\", "/"))
	return filepath.Join(dest, clean), nil
}

func writeLimited(path string, r io.Reader, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode.Perm()|0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, r); err != nil {
		f.Close()
		return fmt.Errorf("write %s: %w", path, err)
	}
	return f.Close()
}

// Normalize lifts the contents of a single top-level directory to the root, which is
// how GitHub and Bolt / Lovable exports are usually laid out.
func Normalize(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	if len(entries) != 1 || !entries[0].IsDir() {
		return nil
	}
	root := filepath.Join(dir, entries[0].Name())
	children, err := os.ReadDir(root)
	if err != nil {
		return err
	}
	for _, c := range children {
		if err := os.Rename(filepath.Join(root, c.Name()), filepath.Join(dir, c.Name())); err != nil {
			return err
		}
	}
	return os.Remove(root)
}

// ValidateGitURL accepts http(s) clone URLs only.
func ValidateGitURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return fmt.Errorf("gitUrl must be an http(s) clone URL")
	}
	return nil
}

// GitOptions controls an authenticated, branch-specific shallow clone.
type GitOptions struct {
	Token  string // installation token for private repositories; embedded in the URL, never logged
	Branch string // empty selects the default branch
}

// FromGit shallow-clones raw into dest and drops the .git directory.
func FromGit(ctx context.Context, raw string, dest string, opts GitOptions) error {
	args := []string{"clone", "--quiet", "--depth", "1"}
	if opts.Branch != "" {
		args = append(args, "--branch", opts.Branch)
	}
	if opts.Token != "" {
		raw = withToken(raw, opts.Token)
	}
	args = append(args, raw, dest)
	cmd := exec.CommandContext(ctx, "git", args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if opts.Token != "" {
			msg = strings.ReplaceAll(msg, opts.Token, "***")
		}
		if len(msg) > 400 {
			msg = msg[:400]
		}
		return fmt.Errorf("git clone: %v: %s", err, msg)
	}
	return os.RemoveAll(filepath.Join(dest, ".git"))
}

// withToken turns an https clone URL into an authenticated one for GitHub.
func withToken(raw, token string) string {
	if !strings.HasPrefix(raw, "https://") {
		return raw
	}
	if strings.Contains(raw, "@") {
		return raw
	}
	return "https://x-access-token:" + token + "@" + strings.TrimPrefix(raw, "https://")
}

// RepoFullName extracts "owner/name" from a GitHub clone or web URL; "" if it is not one.
func RepoFullName(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host != "github.com" && u.Host != "www.github.com" {
		return ""
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) < 2 {
		return ""
	}
	return parts[0] + "/" + strings.TrimSuffix(parts[1], ".git")
}

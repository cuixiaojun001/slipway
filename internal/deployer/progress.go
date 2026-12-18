package deployer

import (
	"bufio"
	"io"
	"strings"
)

// cleanProgress drops BuildKit's per-byte progress lines so the log keeps step headers,
// build output and errors instead of a stream of digests.
type cleanProgress struct {
	out io.Writer
}

func (c cleanProgress) Write(p []byte) (int, error) {
	sc := bufio.NewScanner(strings.NewReader(string(p)))
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	var kept []string
	for sc.Scan() {
		line := sc.Text()
		if noisy(line) {
			continue
		}
		kept = append(kept, line)
	}
	if len(kept) == 0 {
		return len(p), nil
	}
	if _, err := io.WriteString(c.out, strings.Join(kept, "\n")+"\n"); err != nil {
		return 0, err
	}
	return len(p), nil
}

func noisy(line string) bool {
	for _, s := range []string{"sha256:", "retrying in", "extracting", "resolve docker.io", "transferring", "pushing layers", "exporting layers", "exporting to image", "exporting manifest", "naming to"} {
		if strings.Contains(line, s) {
			return true
		}
	}
	return false
}

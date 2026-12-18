package deployer

import (
	"context"
	"fmt"
	"io"
	"path/filepath"

	"github.com/moby/buildkit/client"
	"github.com/moby/buildkit/util/progress/progressui"
	"github.com/tonistiigi/fsutil"
)

// Build builds dir with the given Dockerfile on the in-cluster BuildKit daemon,
// streaming plain-text progress to out, and pushes the result as image.
func Build(ctx context.Context, buildkitAddr, dir, dockerfile, image string, out io.Writer) error {
	c, err := client.New(ctx, buildkitAddr)
	if err != nil {
		return fmt.Errorf("connect to buildkit: %w", err)
	}
	defer c.Close()

	contextFS, err := fsutil.NewFS(dir)
	if err != nil {
		return err
	}
	dockerfileFS, err := fsutil.NewFS(dir)
	if err != nil {
		return err
	}
	display, err := progressui.NewDisplay(out, progressui.PlainMode)
	if err != nil {
		return err
	}
	status := make(chan *client.SolveStatus)
	go func() { _, _ = display.UpdateFrom(ctx, status) }()

	_, err = c.Solve(ctx, nil, client.SolveOpt{
		Frontend:      "dockerfile.v0",
		FrontendAttrs: map[string]string{"filename": filepath.Base(dockerfile)},
		LocalMounts: map[string]fsutil.FS{
			"context":    contextFS,
			"dockerfile": dockerfileFS,
		},
		Exports: []client.ExportEntry{{
			Type: "image",
			Attrs: map[string]string{
				"name": image,
				"push": "true",
			},
		}},
	}, status)
	return err
}

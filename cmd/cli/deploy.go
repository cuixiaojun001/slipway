package main

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/cuixiaojun001/slipway/internal/naming"
)

// Directories that are rebuilt inside the image and never need uploading.
var excludedDirs = map[string]bool{
	"node_modules": true, ".git": true, ".next": true, "dist": true, "build": true,
	"__pycache__": true, ".venv": true, "venv": true, ".slipway": true,
}

const maxUploadFile = 100 << 20

var deployCmd = &cobra.Command{
	Use:   "deploy [dir]",
	Short: "Build your project and put it online",
	Long: `Build your project and put it online.
The project name comes from the source folder or Git repository unless you pass --name.
New projects prompt for a workspace in a terminal. Without a prompt, accounts default
to personal and automation tokens use team. Existing projects keep their workspace.
Use --workspace personal or --workspace team to select the destination explicitly.`,
	Example: "  slipway deploy\n  slipway deploy ./my-app --workspace personal\n  slipway deploy --repo https://github.com/you/your-app --workspace team",
	Aliases: []string{"up"},
	Args:    cobra.MaximumNArgs(1),
	RunE:    runDeploy,
}

func init() {
	deployCmd.Flags().StringVar(&repoFlag, "repo", "", "public Git repository to deploy instead of a local directory")
	deployCmd.Flags().StringVar(&nameFlag, "name", "", "override the source folder or repository name")
}

// interruptContext returns a context that Ctrl-C cancels, so a deploy can stop waiting
// and explain what happens next instead of being killed.
func interruptContext() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}

func runDeploy(cmd *cobra.Command, args []string) error {
	workspace, err := workspaceOption(cmd)
	if err != nil {
		return err
	}
	src := deployInput{Name: nameFlag, Repo: repoFlag, Workspace: workspace}
	if len(args) == 1 {
		src.Path = args[0]
	} else if src.Repo == "" {
		src.Path = "."
	}
	if err := src.resolve(); err != nil {
		return err
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	c := newClient(cfg)
	out := cmd.OutOrStdout()
	p, err := c.ensureProject(cmd.Context(), src.Name, workspace, interactiveInput(cmd), out)
	if err != nil {
		return err
	}
	ctx, stop := interruptContext()
	defer stop()
	disp := newDeployDisplay(out, 0)
	if src.Repo != "" {
		disp.announce(fmt.Sprintf("Fetching %s…", src.Repo))
	} else {
		disp.announce(fmt.Sprintf("Uploading %s…", src.Name))
	}
	d, err := src.start(ctx, c)
	if err != nil {
		if ctx.Err() != nil {
			fmt.Fprintln(out, "\nStopped before the upload finished. Run `slipway status` to see whether a deployment was started.")
			return errInterrupted
		}
		return err
	}

	// The deployment id only exists once the server has accepted the source.
	disp.id = d.ID
	return followDeployment(ctx, c, p, d, disp)
}

// Resolve the source and its default name together before creating any project.
func (src *deployInput) resolve() error {
	if src.Repo != "" {
		if src.Path != "" {
			return fmt.Errorf("choose either a local directory or a Git repository")
		}
		u, err := url.Parse(src.Repo)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || strings.Trim(u.Path, "/") == "" {
			return fmt.Errorf("provide an HTTP or HTTPS Git repository URL")
		}
		if src.Name == "" {
			src.Name = sanitizeName(strings.TrimSuffix(path.Base(u.Path), ".git"))
		}
	} else {
		if src.Path == "" {
			return fmt.Errorf("provide a project directory or a Git repository")
		}
		dir, err := filepath.Abs(src.Path)
		if err != nil {
			return fmt.Errorf("resolve project directory: %w", err)
		}
		info, err := os.Stat(dir)
		if err != nil {
			return fmt.Errorf("check project directory: %w", err)
		}
		if !info.IsDir() {
			return fmt.Errorf("%q is not a directory", src.Path)
		}
		if src.Name == "" {
			src.Name = sanitizeName(dir)
		}
		// WalkDir skips a symlink at the root. Keep its user-facing name above.
		src.Path, err = filepath.EvalSymlinks(dir)
		if err != nil {
			return fmt.Errorf("resolve project directory: %w", err)
		}
	}
	return naming.ValidateProjectName(src.Name)
}

func (src deployInput) start(ctx context.Context, c *client) (deployment, error) {
	var d deployment
	if src.Repo != "" {
		err := c.jsonWithContext(ctx, http.MethodPost, "/projects/"+src.Name+"/deploy", map[string]string{"gitUrl": src.Repo}, &d)
		return d, err
	}
	archive, err := packTarGZ(src.Path)
	if err != nil {
		return d, err
	}
	defer os.Remove(archive)
	f, err := os.Open(archive)
	if err != nil {
		return d, err
	}
	defer f.Close()
	return uploadSource(ctx, c, src.Name, f)
}

// uploadSource streams a tar.gz to the server as the multipart "source" field.
func uploadSource(ctx context.Context, c *client, name string, r io.Reader) (deployment, error) {
	var d deployment
	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	go func() {
		part, err := mw.CreateFormFile("source", "source.tar.gz")
		if err == nil {
			_, err = io.Copy(part, r)
		}
		if err == nil {
			err = mw.Close()
		}
		pw.CloseWithError(err)
	}()
	resp, err := c.doWithContext(ctx, http.MethodPost, "/projects/"+name+"/deploy", mw.FormDataContentType(), pr)
	if err != nil {
		return d, err
	}
	defer resp.Body.Close()
	if err := json.NewDecoder(resp.Body).Decode(&d); err != nil {
		return d, fmt.Errorf("decode response: %w", err)
	}
	return d, nil
}

// packTarGZ writes the directory to a tar.gz, skipping dependency folders and large files.
func packTarGZ(dir string) (string, error) {
	tmp, err := os.CreateTemp("", "slipway-upload-*.tar.gz")
	if err != nil {
		return "", err
	}
	gz := gzip.NewWriter(tmp)
	tw := tar.NewWriter(gz)
	closeAll := func(err error) (string, error) {
		if cerr := tw.Close(); err == nil {
			err = cerr
		}
		if cerr := gz.Close(); err == nil {
			err = cerr
		}
		if cerr := tmp.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			os.Remove(tmp.Name())
			return "", err
		}
		return tmp.Name(), nil
	}

	err = filepath.WalkDir(dir, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		if entry.IsDir() {
			if excludedDirs[entry.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() {
			return nil
		}
		if strings.HasPrefix(entry.Name(), ".DS_Store") || info.Size() > maxUploadFile {
			return nil
		}
		if err := tw.WriteHeader(&tar.Header{
			Name:    filepath.ToSlash(rel),
			Mode:    int64(info.Mode().Perm()),
			Size:    info.Size(),
			ModTime: info.ModTime(),
		}); err != nil {
			return err
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = io.Copy(tw, f)
		return err
	})
	return closeAll(err)
}

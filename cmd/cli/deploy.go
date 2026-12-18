package main

import (
	"archive/tar"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"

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
	Short: "Build and roll out a directory (default: current directory) or a public Git repository",
	Args:  cobra.MaximumNArgs(1),
	RunE:  runDeploy,
}

func init() {
	deployCmd.Flags().StringVar(&repoFlag, "repo", "", "public Git repository to deploy instead of a local directory")
	deployCmd.Flags().StringVar(&nameFlag, "name", "", "project name (defaults to the directory name)")
}

func runDeploy(cmd *cobra.Command, args []string) error {
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	c := newClient(cfg)

	dir := "."
	if len(args) == 1 {
		dir = args[0]
	} else if wd, err := os.Getwd(); err == nil {
		dir = wd
	}
	name := nameFlag
	if name == "" {
		name = sanitizeName(dir)
	}
	if err := naming.ValidateProjectName(name); err != nil {
		return err
	}
	p, err := c.ensureProject(name)
	if err != nil {
		return err
	}

	var d deployment
	if repoFlag != "" {
		if err := c.json(http.MethodPost, "/projects/"+name+"/deploy", map[string]string{"gitUrl": repoFlag}, &d); err != nil {
			return err
		}
	} else {
		archive, err := packTarGZ(dir)
		if err != nil {
			return err
		}
		defer os.Remove(archive)
		f, err := os.Open(archive)
		if err != nil {
			return err
		}
		defer f.Close()
		pr, pw := io.Pipe()
		mw := multipart.NewWriter(pw)
		go func() {
			part, err := mw.CreateFormFile("source", "source.tar.gz")
			if err == nil {
				_, err = io.Copy(part, f)
			}
			if err == nil {
				err = mw.Close()
			}
			pw.CloseWithError(err)
		}()
		resp, err := c.do(http.MethodPost, "/projects/"+name+"/deploy", mw.FormDataContentType(), pr)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if err := json.NewDecoder(resp.Body).Decode(&d); err != nil {
			return fmt.Errorf("decode response: %w", err)
		}
	}

	fmt.Printf("deploying %s (deployment %d)\n", name, d.ID)
	if err := streamLogs(c, d.LogsURL); err != nil {
		return err
	}
	if err := c.json(http.MethodGet, fmt.Sprintf("/deployments/%d", d.ID), nil, &d); err != nil {
		return err
	}
	if d.Status != "running" {
		return fmt.Errorf("deployment %d %s: %s", d.ID, d.Status, d.Error)
	}
	fmt.Printf("\nlive at http://%s\n", p.Host)
	return nil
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

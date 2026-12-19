package detect

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"strconv"
	"strings"
)

type Framework string

const (
	Dockerfile Framework = "dockerfile"
	Next       Framework = "next"
	Vite       Framework = "vite"
	Node       Framework = "node"
	PythonWeb  Framework = "python-web"
	Streamlit  Framework = "streamlit"
	Static     Framework = "static"
	Go         Framework = "go"
	PHP        Framework = "php"
	Rust       Framework = "rust"
)

var ErrUnsupported = errors.New("detect: unsupported project (no Dockerfile, package.json, index.html, Python, Go, PHP or Rust app found)")

// ServerKind tells the build recipe which server to run for a Python web app.
const (
	ServerASGI = "asgi"
	ServerWSGI = "wsgi"
)

type Result struct {
	Framework      Framework
	Port           int
	PackageManager string
	BuildScript    string // Node: package.json "build" command; Rust: crate name; Go: module path. Empty if none
	StartScript    string // package.json "start" command, empty if none
	ServerKind     string // ServerASGI or ServerWSGI for Python web apps
}

// DefaultPort returns the port a framework is served on; 0 when it depends on the image.
func DefaultPort(framework Framework) int {
	switch framework {
	case Next, Node:
		return 3000
	case Vite, Static:
		return 80
	case PythonWeb:
		return 8000
	case Streamlit:
		return 8501
	case Go, Rust:
		return 8080
	case PHP:
		return 80 // php:*-apache serves on Apache's port 80
	}
	return 0
}

// Detect inspects a source tree and decides how it should be built and served.
func Detect(fsys fs.FS) (Result, error) {
	if exists(fsys, "Dockerfile") {
		return Result{Framework: Dockerfile, Port: dockerfilePort(fsys)}, nil
	}
	if pkg, ok := readPackageJSON(fsys); ok {
		if r, err := detectNode(pkg, fsys); err == nil {
			return r, nil
		}
	}
	if deps, ok := readPythonDeps(fsys); ok {
		if r, err := detectPython(deps); err == nil {
			return r, nil
		}
	}
	if exists(fsys, "go.mod") {
		return Result{Framework: Go, Port: 8080, BuildScript: firstGoModule(fsys)}, nil
	}
	if exists(fsys, "composer.json") || (exists(fsys, "index.php") && !exists(fsys, "index.html")) {
		return Result{Framework: PHP, Port: 80}, nil
	}
	if exists(fsys, "Cargo.toml") {
		return Result{Framework: Rust, Port: 8080, BuildScript: cargoPackageName(fsys)}, nil
	}
	if exists(fsys, "index.html") {
		return Result{Framework: Static, Port: 80}, nil
	}
	return Result{}, ErrUnsupported
}

// firstGoModule returns the module path, stored on Result.BuildScript; the Go recipe
// itself builds every package in the module and does not need it.
func firstGoModule(fsys fs.FS) string {
	b, err := fs.ReadFile(fsys, "go.mod")
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, "module ") {
			return strings.TrimSpace(strings.TrimPrefix(line, "module "))
		}
	}
	return ""
}

// cargoPackageName reads the binary name from Cargo.toml so the runtime image can copy it.
func cargoPackageName(fsys fs.FS) string {
	b, err := fs.ReadFile(fsys, "Cargo.toml")
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "name") {
			for _, part := range strings.SplitN(line, "=", 2) {
				if strings.Contains(part, "\"") || strings.Contains(part, "'") {
					return strings.Trim(strings.TrimSpace(part), "\"'")
				}
			}
		}
	}
	return "app"
}

func exists(fsys fs.FS, name string) bool {
	_, err := fs.Stat(fsys, name)
	return err == nil
}

type packageJSON struct {
	Dependencies    map[string]string `json:"dependencies"`
	DevDependencies map[string]string `json:"devDependencies"`
	Scripts         map[string]string `json:"scripts"`
}

func readPackageJSON(fsys fs.FS) (packageJSON, bool) {
	var pkg packageJSON
	b, err := fs.ReadFile(fsys, "package.json")
	if err != nil {
		return pkg, false
	}
	if err := json.Unmarshal(b, &pkg); err != nil {
		return pkg, false
	}
	return pkg, true
}

func detectNode(pkg packageJSON, fsys fs.FS) (Result, error) {
	deps := pkg.Dependencies
	for k, v := range pkg.DevDependencies {
		if deps == nil {
			deps = map[string]string{}
		}
		deps[k] = v
	}
	pm := packageManager(fsys)
	r := Result{Port: 3000, PackageManager: pm, BuildScript: pkg.Scripts["build"], StartScript: pkg.Scripts["start"]}
	switch {
	case deps["next"] != "":
		r.Framework = Next
		return r, nil
	case deps["vite"] != "":
		r.Framework, r.Port = Vite, 80
		return r, nil
	case len(deps) > 0 || pkg.Scripts["start"] != "":
		r.Framework = Node
		return r, nil
	}
	return Result{}, fmt.Errorf("%w: package.json has no dependencies and no start script", ErrUnsupported)
}

func packageManager(fsys fs.FS) string {
	switch {
	case exists(fsys, "pnpm-lock.yaml"):
		return "pnpm"
	case exists(fsys, "yarn.lock"):
		return "yarn"
	case exists(fsys, "bun.lock"), exists(fsys, "bun.lockb"):
		return "bun"
	default:
		return "npm"
	}
}

func readPythonDeps(fsys fs.FS) (string, bool) {
	var sb strings.Builder
	found := false
	for _, name := range []string{"requirements.txt", "pyproject.toml", "Pipfile"} {
		b, err := fs.ReadFile(fsys, name)
		if err != nil {
			continue
		}
		sb.Write(b)
		sb.WriteByte('\n')
		found = true
	}
	return strings.ToLower(sb.String()), found
}

func detectPython(deps string) (Result, error) {
	if strings.Contains(deps, "streamlit") {
		return Result{Framework: Streamlit, Port: 8501}, nil
	}
	if strings.Contains(deps, "flask") {
		return Result{Framework: PythonWeb, Port: 8000, ServerKind: ServerWSGI}, nil
	}
	for _, fw := range []string{"fastapi", "uvicorn", "starlette", "tornado", "sanic"} {
		if strings.Contains(deps, fw) {
			return Result{Framework: PythonWeb, Port: 8000, ServerKind: ServerASGI}, nil
		}
	}
	return Result{}, fmt.Errorf("%w: Python project without a known web framework", ErrUnsupported)
}

// dockerfilePort reads the first EXPOSE instruction; 8080 is the convention when none is declared.
func dockerfilePort(fsys fs.FS) int {
	b, err := fs.ReadFile(fsys, "Dockerfile")
	if err != nil {
		return 8080
	}
	for _, line := range strings.Split(string(b), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && strings.EqualFold(fields[0], "EXPOSE") {
			if p, err := strconv.Atoi(strings.Split(fields[1], "/")[0]); err == nil {
				return p
			}
		}
	}
	return 8080
}

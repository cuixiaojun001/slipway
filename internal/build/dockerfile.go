package build

import (
	"fmt"
	"io/fs"
	"strings"

	"github.com/cuixiaojun001/slipway/internal/detect"
)

const (
	nodeImage   = "node:22-alpine"
	bunImage    = "oven/bun:1"
	pythonImage = "python:3.12-slim"
	nginxImage  = "nginx:alpine"
	goImage     = "golang:1.23-alpine"
	rustImage   = "rust:1-alpine"
	phpImage    = "php:8.3-apache"
	alpineImage = "alpine:3.20"

	// NginxConfPath is where the server writes NginxConf inside the build context.
	NginxConfPath = ".slipway/nginx.conf"

	// NginxConf serves a static single-page app with history-mode routing fallback.
	NginxConf = `server {
    listen 80;
    root /usr/share/nginx/html;
    index index.html;
    location / {
        try_files $uri $uri/ /index.html;
    }
}
`
)

// Dockerfile returns a Dockerfile for a detected project. File names are looked up
// in fsys so that only existing files are copied and the right commands run.
func Dockerfile(fsys fs.FS, r detect.Result) (string, error) {
	switch r.Framework {
	case detect.Next, detect.Node:
		return nodeDockerfile(fsys, r), nil
	case detect.Vite:
		return viteDockerfile(fsys, r), nil
	case detect.PythonWeb:
		return pythonWebDockerfile(fsys, r), nil
	case detect.Streamlit:
		return streamlitDockerfile(fsys), nil
	case detect.Static:
		return staticDockerfile(), nil
	case detect.Go:
		return goDockerfile(), nil
	case detect.PHP:
		return phpDockerfile(fsys), nil
	case detect.Rust:
		return rustDockerfile(r), nil
	case detect.Dockerfile:
		return "", fmt.Errorf("build: project already has a Dockerfile")
	}
	return "", fmt.Errorf("build: no Dockerfile recipe for framework %q", r.Framework)
}

func has(fsys fs.FS, name string) bool {
	_, err := fs.Stat(fsys, name)
	return err == nil
}

// firstExisting returns the first name present in fsys, or the last name as the default.
func firstExisting(fsys fs.FS, names ...string) string {
	for _, n := range names {
		if has(fsys, n) {
			return n
		}
	}
	return names[len(names)-1]
}

func render(lines []string) string { return strings.Join(lines, "\n") + "\n" }

func nodeLockfiles(fsys fs.FS) []string {
	var files []string
	for _, name := range []string{"package.json", "package-lock.json", "pnpm-lock.yaml", "yarn.lock", "bun.lock", "bun.lockb"} {
		if has(fsys, name) {
			files = append(files, name)
		}
	}
	return files
}

func installCmd(fsys fs.FS, pm string) string {
	switch pm {
	case "pnpm":
		return "--mount=type=cache,target=/root/.local/share/pnpm/store corepack enable && pnpm install --frozen-lockfile"
	case "yarn":
		return "--mount=type=cache,target=/usr/local/share/.cache/yarn corepack enable && yarn install --frozen-lockfile"
	case "bun":
		return "--mount=type=cache,target=/root/.bun/install/cache bun install"
	default:
		if has(fsys, "package-lock.json") {
			return "--mount=type=cache,target=/root/.npm npm ci"
		}
		return "--mount=type=cache,target=/root/.npm npm install"
	}
}

func runCmd(pm, script string) string {
	switch pm {
	case "pnpm", "bun":
		return pm + " run " + script
	case "yarn":
		return "yarn " + script
	default:
		return "npm run " + script
	}
}

func execCmd(pm, pkg string, args ...string) string {
	runner := "npx"
	if pm == "bun" {
		runner = "bunx"
	}
	return strings.Join(append([]string{runner, pkg}, args...), " ")
}

func nodeDockerfile(fsys fs.FS, r detect.Result) string {
	image, user := nodeImage, "node"
	if r.PackageManager == "bun" {
		image, user = bunImage, "bun"
	}
	build := ""
	if r.BuildScript != "" {
		build = runCmd(r.PackageManager, "build")
	} else if r.Framework == detect.Next {
		build = execCmd(r.PackageManager, "next", "build")
	}
	start := execCmd(r.PackageManager, "next", "start")
	if r.StartScript != "" || r.Framework != detect.Next {
		start = runCmd(r.PackageManager, "start")
	}
	lines := []string{
		"FROM " + image,
		"WORKDIR /app",
		"ENV NEXT_TELEMETRY_DISABLED=1",
		"COPY " + strings.Join(nodeLockfiles(fsys), " ") + " ./",
		"RUN " + installCmd(fsys, r.PackageManager),
		"COPY . .",
	}
	if build != "" {
		lines = append(lines, "RUN "+build)
	}
	return render(append(lines,
		"ENV NODE_ENV=production PORT=3000 HOSTNAME=0.0.0.0",
		"RUN chown -R "+user+" /app",
		"USER "+user,
		"EXPOSE 3000",
		"CMD "+start,
	))
}

func viteDockerfile(fsys fs.FS, r detect.Result) string {
	build := execCmd(r.PackageManager, "vite", "build")
	if r.BuildScript != "" {
		build = runCmd(r.PackageManager, "build")
	}
	return render([]string{
		"FROM " + nodeImage + " AS build",
		"WORKDIR /app",
		"COPY " + strings.Join(nodeLockfiles(fsys), " ") + " ./",
		"RUN " + installCmd(fsys, r.PackageManager),
		"COPY . .",
		"RUN " + build,
		"",
		"FROM " + nginxImage,
		"COPY --from=build /app/dist /usr/share/nginx/html",
		"COPY " + NginxConfPath + " /etc/nginx/conf.d/default.conf",
		"EXPOSE 80",
	})
}

// pythonBase installs dependencies from whichever manifests exist, plus extra packages
// the server needs (uvicorn, gunicorn or streamlit) that the project may not list.
func pythonBase(fsys fs.FS, extra ...string) []string {
	lines := []string{"FROM " + pythonImage, "WORKDIR /app", "ENV PYTHONDONTWRITEBYTECODE=1 PYTHONUNBUFFERED=1"}
	var targets []string
	if has(fsys, "requirements.txt") {
		lines = append(lines, "COPY requirements.txt ./")
		targets = append(targets, "-r requirements.txt")
	}
	if has(fsys, "pyproject.toml") {
		lines = append(lines, "COPY pyproject.toml ./")
		targets = append(targets, ".")
	}
	if len(targets) > 0 {
		lines = append(lines, "RUN --mount=type=cache,target=/root/.cache/pip pip install "+strings.Join(targets, " "))
	}
	if len(extra) > 0 {
		lines = append(lines, "RUN --mount=type=cache,target=/root/.cache/pip pip install "+strings.Join(extra, " "))
	}
	return lines
}

func pythonTail(port int, cmd string) []string {
	return []string{
		"COPY . .",
		"RUN useradd -m app && chown -R app /app",
		"USER app",
		fmt.Sprintf("EXPOSE %d", port),
		cmd,
	}
}

func pythonWebDockerfile(fsys fs.FS, r detect.Result) string {
	entry := strings.TrimSuffix(firstExisting(fsys, "main.py", "app.py", "server.py", "api.py"), ".py")
	var lines []string
	var cmd string
	if r.ServerKind == detect.ServerWSGI {
		lines = pythonBase(fsys, "gunicorn")
		cmd = `CMD ["gunicorn", "--bind", "0.0.0.0:8000", "` + entry + `:app"]`
	} else {
		lines = pythonBase(fsys, "uvicorn")
		cmd = `CMD ["uvicorn", "` + entry + `:app", "--host", "0.0.0.0", "--port", "8000"]`
	}
	return render(append(lines, pythonTail(8000, cmd)...))
}

func streamlitDockerfile(fsys fs.FS) string {
	entry := firstExisting(fsys, "app.py", "streamlit_app.py", "main.py", "Home.py")
	lines := pythonBase(fsys, "streamlit")
	cmd := `CMD ["streamlit", "run", "` + entry + `", "--server.address", "0.0.0.0", "--server.port", "8501", "--server.headless", "true"]`
	return render(append(lines, pythonTail(8501, cmd)...))
}

// goDockerfile builds the module with cached modules and runs the binary on a small image.
func goDockerfile() string {
	return render([]string{
		"FROM " + goImage + " AS build",
		"WORKDIR /app",
		"ENV GOPROXY=https://proxy.golang.org,https://goproxy.cn,direct",
		"COPY go.mod go.sum* ./",
		"RUN --mount=type=cache,target=/go/pkg/mod go mod download",
		"COPY . .",
		"RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build CGO_ENABLED=0 go build -o /out/app .",
		"",
		"FROM " + alpineImage,
		"RUN apk add --no-cache ca-certificates",
		"COPY --from=build /out/app /app",
		"RUN adduser -D -u 10001 app && mkdir /data && chown app /data",
		"USER app",
		"EXPOSE 8080",
		`CMD ["/app"]`,
	})
}

// phpDockerfile serves a PHP site with Apache and PDO Postgres; composer dependencies
// are installed in a separate stage when a composer.json exists.
func phpDockerfile(fsys fs.FS) string {
	lines := []string{}
	if has(fsys, "composer.json") {
		lines = append(lines,
			"FROM composer:2 AS deps",
			"WORKDIR /app",
			"COPY . .",
			"RUN composer install --no-dev --no-interaction --no-progress --ignore-platform-reqs",
		)
	}
	lines = append(lines,
		"FROM "+phpImage,
		"RUN apt-get update && apt-get install -y --no-install-recommends libpq-dev && rm -rf /var/lib/apt/lists/* && docker-php-ext-install pdo pdo_pgsql",
	)
	if has(fsys, "composer.json") {
		lines = append(lines, "COPY --from=deps /app/vendor /var/www/html/vendor")
	}
	lines = append(lines,
		"COPY . /var/www/html",
		"EXPOSE 8080",
	)
	return render(lines)
}

// rustDockerfile builds the crate in release mode with cached cargo registries.
func rustDockerfile(r detect.Result) string {
	name := r.BuildScript
	if name == "" {
		name = "app"
	}
	return render([]string{
		"FROM " + rustImage + " AS build",
		"WORKDIR /app",
		"COPY . .",
		"RUN --mount=type=cache,target=/usr/local/cargo/registry --mount=type=cache,target=/app/target cargo build --release && cp target/release/" + name + " /out-app",
		"",
		"FROM " + alpineImage,
		"RUN apk add --no-cache ca-certificates && adduser -D -u 10001 app",
		"COPY --from=build /out-app /app",
		"USER app",
		"EXPOSE 8080",
		`CMD ["/app"]`,
	})
}

// staticDockerfile serves a plain HTML/CSS/JS site; NginxConf must be written into the context.
func staticDockerfile() string {
	return render([]string{
		"FROM " + nginxImage,
		"COPY . /usr/share/nginx/html",
		"COPY " + NginxConfPath + " /etc/nginx/conf.d/default.conf",
		"EXPOSE 80",
	})
}

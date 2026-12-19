package build

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/cuixiaojun001/slipway/internal/detect"
)

func fsWith(files map[string]string) fstest.MapFS {
	fsys := fstest.MapFS{}
	for name, content := range files {
		fsys[name] = &fstest.MapFile{Data: []byte(content)}
	}
	return fsys
}

func requireLines(t *testing.T, df string, wants ...string) {
	t.Helper()
	lines := strings.Split(df, "\n")
	for _, want := range wants {
		found := false
		for _, l := range lines {
			if l == want {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("Dockerfile is missing line %q\n%s", want, df)
		}
	}
}

func forbidLines(t *testing.T, df string, prefix string) {
	t.Helper()
	for _, l := range strings.Split(df, "\n") {
		if strings.HasPrefix(l, prefix) {
			t.Errorf("Dockerfile must not contain %q\n%s", l, df)
		}
	}
}

func TestNodeDockerfileWithScripts(t *testing.T) {
	fsys := fsWith(map[string]string{
		"package.json":     `{"scripts":{"build":"next build","start":"next start"}}`,
		"pnpm-lock.yaml":   "",
		"src/app/page.tsx": "",
	})
	df, err := Dockerfile(fsys, detect.Result{Framework: detect.Next, Port: 3000, PackageManager: "pnpm", BuildScript: "build", StartScript: "start"})
	if err != nil {
		t.Fatal(err)
	}
	requireLines(t, df,
		"FROM node:22-alpine",
		"COPY package.json pnpm-lock.yaml ./",
		"RUN --mount=type=cache,target=/root/.local/share/pnpm/store corepack enable && pnpm install --frozen-lockfile",
		"RUN pnpm run build",
		"USER node",
		"EXPOSE 3000",
		"CMD pnpm run start",
	)
	forbidLines(t, df, "COPY package-lock.json")
}

func TestNodeDockerfileNpmWithoutScripts(t *testing.T) {
	fsys := fsWith(map[string]string{"package.json": `{"dependencies":{"express":"5"}}`})
	df, err := Dockerfile(fsys, detect.Result{Framework: detect.Node, Port: 3000, PackageManager: "npm"})
	if err != nil {
		t.Fatal(err)
	}
	requireLines(t, df, "RUN --mount=type=cache,target=/root/.npm npm install", "CMD npm run start")
	for _, l := range strings.Split(df, "\n") {
		if strings.HasPrefix(l, "RUN ") && !strings.HasPrefix(l, "RUN --mount=type=cache,target=/root/.npm npm install") && !strings.HasPrefix(l, "RUN chown") {
			t.Errorf("Node app without a build script must not have a build step, found %q", l)
		}
	}
}

func TestNextDockerfileWithoutScriptsFallsBackToNextCli(t *testing.T) {
	fsys := fsWith(map[string]string{"package.json": `{"dependencies":{"next":"15"}}`, "package-lock.json": ""})
	df, err := Dockerfile(fsys, detect.Result{Framework: detect.Next, Port: 3000, PackageManager: "npm"})
	if err != nil {
		t.Fatal(err)
	}
	requireLines(t, df, "RUN --mount=type=cache,target=/root/.npm npm ci", "RUN npx next build", "CMD npx next start")
}

func TestViteDockerfile(t *testing.T) {
	fsys := fsWith(map[string]string{"package.json": `{"scripts":{"build":"vite build"}}`, "yarn.lock": ""})
	df, err := Dockerfile(fsys, detect.Result{Framework: detect.Vite, Port: 80, PackageManager: "yarn", BuildScript: "build"})
	if err != nil {
		t.Fatal(err)
	}
	requireLines(t, df,
		"FROM node:22-alpine AS build",
		"COPY package.json yarn.lock ./",
		"RUN --mount=type=cache,target=/usr/local/share/.cache/yarn corepack enable && yarn install --frozen-lockfile",
		"RUN yarn build",
		"FROM nginx:alpine",
		"COPY --from=build /app/dist /usr/share/nginx/html",
		"COPY "+NginxConfPath+" /etc/nginx/conf.d/default.conf",
		"EXPOSE 80",
	)
}

func TestPythonDockerfiles(t *testing.T) {
	t.Run("fastapi with main.py", func(t *testing.T) {
		fsys := fsWith(map[string]string{"requirements.txt": "fastapi\n", "main.py": ""})
		df, err := Dockerfile(fsys, detect.Result{Framework: detect.PythonWeb, Port: 8000, ServerKind: detect.ServerASGI})
		if err != nil {
			t.Fatal(err)
		}
		requireLines(t, df, "FROM python:3.12-slim", "RUN --mount=type=cache,target=/root/.cache/pip pip install -r requirements.txt", "RUN --mount=type=cache,target=/root/.cache/pip pip install uvicorn", "USER app", "EXPOSE 8000", `CMD ["uvicorn", "main:app", "--host", "0.0.0.0", "--port", "8000"]`)
	})

	t.Run("flask with app.py and pyproject", func(t *testing.T) {
		fsys := fsWith(map[string]string{"pyproject.toml": "[project]\n", "app.py": ""})
		df, err := Dockerfile(fsys, detect.Result{Framework: detect.PythonWeb, Port: 8000, ServerKind: detect.ServerWSGI})
		if err != nil {
			t.Fatal(err)
		}
		requireLines(t, df, "RUN --mount=type=cache,target=/root/.cache/pip pip install .", "RUN --mount=type=cache,target=/root/.cache/pip pip install gunicorn", `CMD ["gunicorn", "--bind", "0.0.0.0:8000", "app:app"]`)
	})

	t.Run("streamlit picks streamlit_app.py", func(t *testing.T) {
		fsys := fsWith(map[string]string{"requirements.txt": "streamlit\n", "streamlit_app.py": ""})
		df, err := Dockerfile(fsys, detect.Result{Framework: detect.Streamlit, Port: 8501})
		if err != nil {
			t.Fatal(err)
		}
		requireLines(t, df, "EXPOSE 8501", `CMD ["streamlit", "run", "streamlit_app.py", "--server.address", "0.0.0.0", "--server.port", "8501", "--server.headless", "true"]`)
	})
}

func TestStaticDockerfile(t *testing.T) {
	df, err := Dockerfile(fstest.MapFS{}, detect.Result{Framework: detect.Static, Port: 80})
	if err != nil {
		t.Fatal(err)
	}
	requireLines(t, df, "FROM nginx:alpine", "COPY . /usr/share/nginx/html", "COPY "+NginxConfPath+" /etc/nginx/conf.d/default.conf", "EXPOSE 80")
}

func TestGoPHPAndRustDockerfiles(t *testing.T) {
	df, err := Dockerfile(fstest.MapFS{}, detect.Result{Framework: detect.Go, Port: 8080})
	if err != nil {
		t.Fatal(err)
	}
	requireLines(t, df, "FROM golang:1.23-alpine AS build", "RUN --mount=type=cache,target=/go/pkg/mod go mod download", "COPY --from=build /out/app /app", "USER app", "EXPOSE 8080", `CMD ["/app"]`)
	if !strings.Contains(df, "CGO_ENABLED=0 go build -o /out/app .") {
		t.Errorf("go build command missing:\n%s", df)
	}

	fsys := fsWith(map[string]string{"composer.json": "{}", "index.php": ""})
	df, err = Dockerfile(fsys, detect.Result{Framework: detect.PHP, Port: 8080})
	if err != nil {
		t.Fatal(err)
	}
	requireLines(t, df, "FROM composer:2 AS deps", "RUN composer install --no-dev --no-interaction --no-progress --ignore-platform-reqs", "FROM php:8.3-apache", "RUN apt-get update && apt-get install -y --no-install-recommends libpq-dev && rm -rf /var/lib/apt/lists/* && docker-php-ext-install pdo pdo_pgsql", "COPY --from=deps /app/vendor /var/www/html/vendor", "COPY . /var/www/html")

	df, err = Dockerfile(fstest.MapFS{}, detect.Result{Framework: detect.Rust, Port: 8080, BuildScript: "my-api"})
	if err != nil {
		t.Fatal(err)
	}
	requireLines(t, df, "FROM rust:1-alpine AS build", "COPY --from=build /out-app /app", "EXPOSE 8080")
	if !strings.Contains(df, "cargo build --release && cp target/release/my-api /out-app") {
		t.Errorf("cargo build command missing:\n%s", df)
	}
}

func TestDockerfileRejectsExistingDockerfile(t *testing.T) {
	if _, err := Dockerfile(fstest.MapFS{}, detect.Result{Framework: detect.Dockerfile}); err == nil {
		t.Fatal("expected an error for projects that already have a Dockerfile")
	}
}

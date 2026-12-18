package detect

import (
	"errors"
	"testing"
	"testing/fstest"
)

func TestDetect(t *testing.T) {
	tests := []struct {
		name    string
		files   map[string]string
		want    Result
		wantErr error
	}{
		{
			name:    "dockerfile wins and exposes port",
			files:   map[string]string{"Dockerfile": "FROM node:22\nEXPOSE 8080/tcp\n", "package.json": `{"dependencies":{"next":"15"}}`},
			want:    Result{Framework: Dockerfile, Port: 8080},
		},
		{
			name:    "dockerfile without expose defaults to 8080",
			files:   map[string]string{"Dockerfile": "FROM python:3.12\n"},
			want:    Result{Framework: Dockerfile, Port: 8080},
		},
		{
			name: "next with pnpm",
			files: map[string]string{
				"package.json":  `{"dependencies":{"next":"15.1.0","react":"19"},"scripts":{"build":"next build","start":"next start"}}`,
				"pnpm-lock.yaml": "",
			},
			want: Result{Framework: Next, Port: 3000, PackageManager: "pnpm", BuildScript: "next build", StartScript: "next start"},
		},
		{
			name: "vite with npm",
			files: map[string]string{
				"package.json": `{"devDependencies":{"vite":"6","typescript":"5"},"scripts":{"build":"vite build"}}`,
			},
			want: Result{Framework: Vite, Port: 80, PackageManager: "npm", BuildScript: "vite build"},
		},
		{
			name: "express with yarn",
			files: map[string]string{
				"package.json": `{"dependencies":{"express":"5"}}`,
				"yarn.lock":    "",
			},
			want: Result{Framework: Node, Port: 3000, PackageManager: "yarn"},
		},
		{
			name: "bun lockfile",
			files: map[string]string{
				"package.json": `{"dependencies":{"hono":"4"}}`,
				"bun.lock":     "",
			},
			want: Result{Framework: Node, Port: 3000, PackageManager: "bun"},
		},
		{
			name: "streamlit",
			files: map[string]string{
				"requirements.txt": "streamlit==1.41\npandas\n",
			},
			want: Result{Framework: Streamlit, Port: 8501},
		},
		{
			name: "fastapi in pyproject",
			files: map[string]string{
				"pyproject.toml": "[project]\ndependencies = [\"fastapi\", \"uvicorn\"]\n",
			},
			want: Result{Framework: PythonWeb, Port: 8000, ServerKind: ServerASGI},
		},
		{
			name: "flask",
			files: map[string]string{
				"requirements.txt": "flask==3.1\n",
			},
			want: Result{Framework: PythonWeb, Port: 8000, ServerKind: ServerWSGI},
		},
		{
			name:    "plain html site",
			files:   map[string]string{"index.html": "<html><body>hi</body></html>", "style.css": ""},
			want:    Result{Framework: Static, Port: 80},
		},
		{
			name:    "html site with a dependency-less package.json falls back to static",
			files:   map[string]string{"index.html": "<html></html>", "package.json": "{}"},
			want:    Result{Framework: Static, Port: 80},
		},
		{
			name:    "empty project",
			files:   map[string]string{"README.md": "hi"},
			wantErr: ErrUnsupported,
		},
		{
			name:    "python without web framework",
			files:   map[string]string{"requirements.txt": "numpy\n"},
			wantErr: ErrUnsupported,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fsys := fstest.MapFS{}
			for name, content := range tc.files {
				fsys[name] = &fstest.MapFile{Data: []byte(content)}
			}
			got, err := Detect(fsys)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("Detect error = %v, want %v", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Detect: %v", err)
			}
			if got != tc.want {
				t.Fatalf("Detect = %+v, want %+v", got, tc.want)
			}
		})
	}
}

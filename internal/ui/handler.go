package ui

import (
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"

	"github.com/cuixiaojun001/slipway/web"
)

// Handler serves the built dashboard. Paths that do not match a file fall back to
// index.html so client-side routes such as /p/<project> survive a reload.
func Handler() http.Handler {
	sub, err := fs.Sub(web.Dist(), "dist")
	if err != nil {
		panic(err)
	}
	index, err := fs.ReadFile(sub, "index.html")
	if err != nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "dashboard not built: run `npm install && npm run build` in web/", http.StatusServiceUnavailable)
		})
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/")
		if name != "" {
			if data, err := fs.ReadFile(sub, name); err == nil {
				if strings.HasPrefix(name, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				serve(w, r, name, data)
				return
			}
		}
		w.Header().Set("Cache-Control", "no-cache")
		serve(w, r, "index.html", index)
	})
}

func serve(w http.ResponseWriter, r *http.Request, name string, data []byte) {
	ctype := mime.TypeByExtension(strings.ToLower(path.Ext(name)))
	if ctype == "" {
		ctype = "application/octet-stream"
	}
	if strings.HasSuffix(name, ".html") {
		ctype = "text/html; charset=utf-8"
	}
	w.Header().Set("Content-Type", ctype)
	if r.Method != http.MethodHead {
		_, _ = w.Write(data)
	}
}

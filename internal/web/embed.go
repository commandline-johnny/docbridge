package web

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed static
var staticFiles embed.FS

// FS returns an http.FileSystem rooted at the static/ subdirectory.
// fs.Sub cannot fail here since "static" is a known literal path — panic is unreachable.
func FS() http.FileSystem {
	sub, err := fs.Sub(staticFiles, "static")
	if err != nil {
		panic("web: could not sub static FS: " + err.Error())
	}
	return http.FS(sub)
}

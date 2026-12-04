package web

import (
	"embed"
	"fmt"
	"io/fs"
)

//go:embed all:app
var embedded embed.FS

func Assets() (fs.FS, error) {
	if _, err := fs.Stat(embedded, "app/dist/index.html"); err != nil {
		return nil, fmt.Errorf("frontend assets missing, run npm run build --prefix web")
	}
	return fs.Sub(embedded, "app/dist")
}

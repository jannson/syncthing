//go:build !msyncdebug
// +build !msyncdebug

package api

import (
	"net/http"

	"github.com/syncthing/syncthing/lib/assets"
	"github.com/syncthing/syncthing/lib/sync"
)

type staticsServer struct {
	assetDir string
	assets   map[string]assets.Asset
	mut      sync.RWMutex
	theme    string
}

func newStaticsServer(theme, assetDir string) *staticsServer {
	return &staticsServer{}
}

func (s *staticsServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	http.NotFound(w, r)
}

func (s *staticsServer) setTheme(theme string) {
}

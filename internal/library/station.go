package library

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
)

// Station API, served by `nunatak station`:
//
//	GET /api/station/root                  -> RootInfo
//	GET /api/station/node?level=L&index=I  -> NodeInfo
//	GET /files/{name}                      -> file bytes (supports Range)

// RootInfo describes the station's tree.
type RootInfo struct {
	Root   string `json:"root"`
	Depth  int    `json:"depth"`
	Leaves int    `json:"leaves"`
}

// NodeInfo is one tree node. Interior nodes list their children's hashes;
// leaf nodes (level 0) carry the file.
type NodeInfo struct {
	Level    int      `json:"level"`
	Index    int      `json:"index"`
	Hash     string   `json:"hash"`
	Children []string `json:"children,omitempty"` // hashes of 2*index, 2*index+1 on level-1
	Leaf     *Leaf    `json:"leaf,omitempty"`
}

// StationHandler serves a library folder to field laptops.
func StationHandler(dir string) http.Handler {
	mux := http.NewServeMux()
	tree := func(w http.ResponseWriter) (*Tree, bool) {
		t, err := BuildTree(dir)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return nil, false
		}
		return t, true
	}
	mux.HandleFunc("GET /api/station/root", func(w http.ResponseWriter, r *http.Request) {
		t, ok := tree(w)
		if !ok {
			return
		}
		writeJSON(w, RootInfo{Root: t.Root(), Depth: t.Depth(), Leaves: len(t.Leaves)})
	})
	mux.HandleFunc("GET /api/station/node", func(w http.ResponseWriter, r *http.Request) {
		t, ok := tree(w)
		if !ok {
			return
		}
		level, err1 := strconv.Atoi(r.URL.Query().Get("level"))
		index, err2 := strconv.Atoi(r.URL.Query().Get("index"))
		hash, exists := t.Node(level, index)
		if err1 != nil || err2 != nil || !exists {
			http.Error(w, "no such node", http.StatusNotFound)
			return
		}
		info := NodeInfo{Level: level, Index: index, Hash: hash}
		if level == 0 {
			if len(t.Leaves) > 0 {
				leaf := t.Leaves[index]
				info.Leaf = &leaf
			}
		} else {
			for _, c := range t.Children(level, index) {
				info.Children = append(info.Children, t.Levels[level-1][c])
			}
		}
		writeJSON(w, info)
	})
	mux.HandleFunc("GET /files/{name}", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		if !SafeName(name) {
			http.Error(w, "bad file name", http.StatusBadRequest)
			return
		}
		f, err := os.Open(filepath.Join(dir, name))
		if err != nil {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		defer f.Close()
		st, err := f.Stat()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		http.ServeContent(w, r, name, st.ModTime(), f) // handles Range requests
	})
	return mux
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

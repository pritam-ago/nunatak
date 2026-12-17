// Package library handles the PDF folder: its manifest of document tags
// and the Merkle tree used to sync it with a base station.
package library

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

// ManifestFile is the manifest's name inside the library folder.
const ManifestFile = "manifest.json"

// Manifest tags documents. Keys are document names (file name without .pdf).
//
//	{"documents": {"niosh-cold-stress": {"title": "...", "tags": ["safety"]}}}
type Manifest struct {
	Documents map[string]DocInfo `json:"documents"`
}

// DocInfo describes one document.
type DocInfo struct {
	Title  string   `json:"title,omitempty"`
	Source string   `json:"source,omitempty"`
	Tags   []string `json:"tags,omitempty"`
}

// LoadManifest reads dir/manifest.json. A missing file gives an empty manifest.
func LoadManifest(dir string) (*Manifest, error) {
	m := &Manifest{Documents: map[string]DocInfo{}}
	data, err := os.ReadFile(filepath.Join(dir, ManifestFile))
	if os.IsNotExist(err) {
		return m, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, m); err != nil {
		return nil, fmt.Errorf("parse %s: %w", filepath.Join(dir, ManifestFile), err)
	}
	if m.Documents == nil {
		m.Documents = map[string]DocInfo{}
	}
	return m, nil
}

// Tagged returns the documents carrying tag, sorted.
func (m *Manifest) Tagged(tag string) []string {
	var out []string
	for name, d := range m.Documents {
		for _, t := range d.Tags {
			if t == tag {
				out = append(out, name)
				break
			}
		}
	}
	sort.Strings(out)
	return out
}

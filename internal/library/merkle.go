package library

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// Leaf is one file in the library.
type Leaf struct {
	Name     string `json:"name"`
	FileHash string `json:"file_hash"` // SHA-256 of the file's bytes, hex
	Size     int64  `json:"size"`
}

// Tree is a Merkle tree over a library folder. Leaves are sorted by file
// name. A leaf node's hash is SHA-256("leaf\x00" + name + "\x00" + file
// hash), so renaming a file changes the tree; an interior node's hash is
// SHA-256("node\x00" + left + right); an odd node at the end of a level is
// carried up unchanged. Levels[0] holds the leaf nodes and the last level
// holds the root.
type Tree struct {
	Leaves []Leaf
	Levels [][]string
}

// Synced reports whether a file name belongs in a synced library: PDFs and
// the manifest. Anything else (temporary files, READMEs) is ignored.
func Synced(name string) bool {
	return strings.EqualFold(filepath.Ext(name), ".pdf") || name == ManifestFile
}

// SafeName reports whether name is a plain file name that may be written
// into the library (no folders, no "..", no hidden files).
func SafeName(name string) bool {
	return name != "" && name == filepath.Base(name) && !strings.ContainsAny(name, `/\:`) &&
		!strings.HasPrefix(name, ".") && Synced(name)
}

// Root is the tree's root hash.
func (t *Tree) Root() string {
	top := t.Levels[len(t.Levels)-1]
	return top[0]
}

// Depth is the number of levels.
func (t *Tree) Depth() int { return len(t.Levels) }

// Node returns the hash at (level, index) and whether it exists.
func (t *Tree) Node(level, index int) (string, bool) {
	if level < 0 || level >= len(t.Levels) || index < 0 || index >= len(t.Levels[level]) {
		return "", false
	}
	return t.Levels[level][index], true
}

// Children returns the indexes of a node's children on level-1.
func (t *Tree) Children(level, index int) []int {
	if level == 0 {
		return nil
	}
	below := len(t.Levels[level-1])
	var out []int
	for _, c := range []int{2 * index, 2*index + 1} {
		if c < below {
			out = append(out, c)
		}
	}
	return out
}

func hashLeaf(l Leaf) string {
	h := sha256.Sum256([]byte("leaf\x00" + l.Name + "\x00" + l.FileHash))
	return hex.EncodeToString(h[:])
}

func hashNode(left, right string) string {
	h := sha256.Sum256([]byte("node\x00" + left + right))
	return hex.EncodeToString(h[:])
}

// NewTree builds a tree from leaves (sorted here by name).
func NewTree(leaves []Leaf) *Tree {
	leaves = append([]Leaf(nil), leaves...)
	sort.Slice(leaves, func(a, b int) bool { return leaves[a].Name < leaves[b].Name })
	t := &Tree{Leaves: leaves}
	level := make([]string, len(leaves))
	for i, l := range leaves {
		level[i] = hashLeaf(l)
	}
	if len(level) == 0 {
		h := sha256.Sum256(nil)
		level = []string{hex.EncodeToString(h[:])}
	}
	t.Levels = append(t.Levels, level)
	for len(level) > 1 {
		var up []string
		for i := 0; i < len(level); i += 2 {
			if i+1 < len(level) {
				up = append(up, hashNode(level[i], level[i+1]))
			} else {
				up = append(up, level[i])
			}
		}
		t.Levels = append(t.Levels, up)
		level = up
	}
	return t
}

// hashCache avoids re-hashing unchanged files (same size and mod time).
var hashCache sync.Map // path -> cachedHash

type cachedHash struct {
	size  int64
	mtime int64
	hash  string
}

// FileHash returns the SHA-256 of a file, hex.
func FileHash(path string) (string, int64, error) {
	st, err := os.Stat(path)
	if err != nil {
		return "", 0, err
	}
	if c, ok := hashCache.Load(path); ok {
		ch := c.(cachedHash)
		if ch.size == st.Size() && ch.mtime == st.ModTime().UnixNano() {
			return ch.hash, ch.size, nil
		}
	}
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	sum := hex.EncodeToString(h.Sum(nil))
	hashCache.Store(path, cachedHash{size: st.Size(), mtime: st.ModTime().UnixNano(), hash: sum})
	return sum, n, nil
}

// BuildTree hashes the synced files in dir.
func BuildTree(dir string) (*Tree, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read library %s: %w", dir, err)
	}
	var leaves []Leaf
	for _, e := range entries {
		if e.IsDir() || !Synced(e.Name()) {
			continue
		}
		sum, size, err := FileHash(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		leaves = append(leaves, Leaf{Name: e.Name(), FileHash: sum, Size: size})
	}
	return NewTree(leaves), nil
}

// LeavesUnder returns the leaves covered by node (level, index): leaf
// indexes [index*2^level, (index+1)*2^level).
func (t *Tree) LeavesUnder(level, index int) []Leaf {
	lo := index << level
	hi := min((index+1)<<level, len(t.Leaves))
	if lo >= hi {
		return nil
	}
	return t.Leaves[lo:hi]
}

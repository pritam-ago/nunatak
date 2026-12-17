package library

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// PartDir holds partial downloads inside the library folder.
const PartDir = ".sync"

// Client syncs a field library from a base station.
type Client struct {
	Station string // e.g. http://192.168.1.10:9000
	Dir     string // local library folder
	HTTP    *http.Client
	Logf    func(format string, args ...any)
}

// Result reports what a sync did.
type Result struct {
	Station    string    `json:"station"`
	When       time.Time `json:"when"`
	LocalRoot  string    `json:"local_root"`
	RemoteRoot string    `json:"remote_root"`
	InSync     bool      `json:"in_sync"`    // roots matched before any download
	Downloaded []string  `json:"downloaded"` // new or changed files
	LocalOnly  []string  `json:"local_only"` // files the station does not have (kept)
	Requests   int       `json:"requests"`   // tree requests made while walking
	Bytes      int64     `json:"bytes"`      // file bytes transferred
	Resumed    []string  `json:"resumed"`    // downloads that continued a partial file
}

func (c *Client) logf(format string, args ...any) {
	if c.Logf != nil {
		c.Logf(format, args...)
	}
}

func (c *Client) http() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 10 * time.Minute}
}

func (c *Client) getJSON(ctx context.Context, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(c.Station, "/")+path, nil)
	if err != nil {
		return err
	}
	resp, err := c.http().Do(req)
	if err != nil {
		return fmt.Errorf("station %s unreachable: %w", c.Station, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("station %s%s: HTTP %d %s", c.Station, path, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// Ping checks that the station answers, with a short timeout.
func (c *Client) Ping(ctx context.Context) (RootInfo, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var ri RootInfo
	err := c.getJSON(ctx, "/api/station/root", &ri)
	return ri, err
}

// Sync compares Merkle trees and downloads only new or changed files.
func (c *Client) Sync(ctx context.Context) (Result, error) {
	res := Result{Station: c.Station, When: time.Now().UTC(), Downloaded: []string{}, LocalOnly: []string{}, Resumed: []string{}}
	local, err := BuildTree(c.Dir)
	if err != nil {
		return res, err
	}
	res.LocalRoot = local.Root()

	var root RootInfo
	if err := c.getJSON(ctx, "/api/station/root", &root); err != nil {
		return res, err
	}
	res.Requests++
	res.RemoteRoot = root.Root
	if root.Root == local.Root() {
		res.InSync = true
		c.logf("sync: roots match (%s…), nothing to do", root.Root[:12])
		return res, nil
	}

	// Walk down from the root. A remote node whose hash equals any local
	// node covers exactly the same files (hashes bind names and contents),
	// so that subtree is skipped; only differing subtrees are walked.
	localNodes := map[string][2]int{} // hash -> (level, index)
	for l, level := range local.Levels {
		for i, h := range level {
			localNodes[h] = [2]int{l, i}
		}
	}
	remoteLeaves := map[string]Leaf{}
	same := map[string]bool{} // local file names known to match the station
	type pos struct{ level, index int }
	queue := []pos{{root.Depth - 1, 0}}
	for len(queue) > 0 {
		p := queue[0]
		queue = queue[1:]
		var n NodeInfo
		if err := c.getJSON(ctx, fmt.Sprintf("/api/station/node?level=%d&index=%d", p.level, p.index), &n); err != nil {
			return res, err
		}
		res.Requests++
		if p.level == 0 {
			if n.Leaf != nil {
				remoteLeaves[n.Leaf.Name] = *n.Leaf
			}
			continue
		}
		for i, ch := range n.Children {
			if at, ok := localNodes[ch]; ok {
				for _, l := range local.LeavesUnder(at[0], at[1]) {
					same[l.Name] = true
				}
				continue
			}
			queue = append(queue, pos{p.level - 1, 2*p.index + i})
		}
	}

	localByName := map[string]Leaf{}
	for _, l := range local.Leaves {
		localByName[l.Name] = l
	}
	var need []Leaf
	for name, rl := range remoteLeaves {
		if !SafeName(name) {
			c.logf("sync: skipping unsafe file name %q", name)
			continue
		}
		if ll, ok := localByName[name]; !ok || ll.FileHash != rl.FileHash {
			need = append(need, rl)
		}
	}
	sort.Slice(need, func(a, b int) bool { return need[a].Name < need[b].Name })

	// Files the station does not have are kept, and reported.
	for name := range localByName {
		if _, ok := remoteLeaves[name]; !ok && !same[name] {
			res.LocalOnly = append(res.LocalOnly, name)
		}
	}
	sort.Strings(res.LocalOnly)

	for _, l := range need {
		n, resumed, err := c.download(ctx, l)
		res.Bytes += n
		if resumed {
			res.Resumed = append(res.Resumed, l.Name)
		}
		if err != nil {
			return res, err
		}
		res.Downloaded = append(res.Downloaded, l.Name)
		c.logf("sync: %s updated (%d bytes%s)", l.Name, l.Size, map[bool]string{true: ", resumed", false: ""}[resumed])
	}
	return res, nil
}

// download fetches one file into PartDir, resuming a partial download with
// a Range request, verifies its SHA-256 and renames it into place. A part
// file that fails verification is discarded and fetched once more from
// scratch.
func (c *Client) download(ctx context.Context, l Leaf) (int64, bool, error) {
	parts := filepath.Join(c.Dir, PartDir)
	if err := os.MkdirAll(parts, 0o755); err != nil {
		return 0, false, err
	}
	part := filepath.Join(parts, l.Name+".part")
	var total int64
	resumedAny := false
	for attempt := 0; attempt < 2; attempt++ {
		n, resumed, err := c.fetch(ctx, l, part)
		total += n
		resumedAny = resumedAny || resumed
		if err != nil {
			return total, resumedAny, err // part file kept: the next sync resumes
		}
		sum, _, err := hashFile(part)
		if err != nil {
			return total, resumedAny, err
		}
		if sum == l.FileHash {
			if err := os.Rename(part, filepath.Join(c.Dir, l.Name)); err != nil {
				return total, resumedAny, err
			}
			return total, resumedAny, nil
		}
		c.logf("sync: %s failed hash check, downloading again from scratch", l.Name)
		os.Remove(part)
	}
	return total, resumedAny, fmt.Errorf("sync: %s does not match the station's hash after a full download", l.Name)
}

// fetch appends the missing bytes of the file to part.
func (c *Client) fetch(ctx context.Context, l Leaf, part string) (int64, bool, error) {
	var have int64
	if st, err := os.Stat(part); err == nil {
		have = st.Size()
	}
	if have > l.Size {
		os.Remove(part)
		have = 0
	}
	if have == l.Size && have > 0 {
		return 0, true, nil // complete already; verify
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		strings.TrimRight(c.Station, "/")+"/files/"+url.PathEscape(l.Name), nil)
	if err != nil {
		return 0, false, err
	}
	if have > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", have))
	}
	resp, err := c.http().Do(req)
	if err != nil {
		return 0, false, fmt.Errorf("download %s: %w", l.Name, err)
	}
	defer resp.Body.Close()

	flags := os.O_CREATE | os.O_WRONLY
	resumed := false
	switch resp.StatusCode {
	case http.StatusPartialContent:
		flags |= os.O_APPEND
		resumed = true
	case http.StatusOK:
		flags |= os.O_TRUNC // server ignored Range: start over
	default:
		return 0, false, fmt.Errorf("download %s: HTTP %d", l.Name, resp.StatusCode)
	}
	f, err := os.OpenFile(part, flags, 0o644)
	if err != nil {
		return 0, false, err
	}
	n, copyErr := io.Copy(f, resp.Body)
	closeErr := f.Close()
	if copyErr != nil {
		return n, resumed, fmt.Errorf("download %s interrupted after %d bytes: %w", l.Name, n, copyErr)
	}
	return n, resumed, closeErr
}

func hashFile(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	return hex.EncodeToString(h.Sum(nil)), n, err
}

// ErrNoStation is returned when no station URL is configured.
var ErrNoStation = errors.New("no station configured (start serve with --station http://host:9000)")

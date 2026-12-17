// Package stats keeps anonymous usage aggregates for the Insights view.
//
// Privacy rule: question text is never recorded. A Record holds only the
// outcome, scores, timings, cited document/page and a timestamp, so there
// is no field a question could be written into.
package stats

import (
	"context"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

// MaxRecords is how many recent question records are kept; older ones
// survive only in the running totals.
const MaxRecords = 500

// Ref is a cited document page.
type Ref struct {
	Doc  string `json:"doc"`
	Page int    `json:"page"`
}

// Record is one answered or refused question, without its text.
type Record struct {
	Time     time.Time          `json:"t"`
	Outcome  string             `json:"outcome"` // answered | refused
	Reason   string             `json:"reason,omitempty"`
	Safety   bool               `json:"safety,omitempty"`
	Expanded bool               `json:"expanded,omitempty"`
	Score    float64            `json:"score"`  // top evidence (cosine)
	Stages   map[string]float64 `json:"stages"` // stage -> ms
	TotalMS  float64            `json:"total_ms"`
	Cited    []Ref              `json:"cited,omitempty"`
}

// Totals aggregate every question since the last reset.
type Totals struct {
	Questions int                `json:"questions"`
	Answered  int                `json:"answered"`
	Refused   int                `json:"refused"`
	Safety    int                `json:"safety"`
	AnswerMS  float64            `json:"answer_ms"` // sum over answered
	RefuseMS  float64            `json:"refuse_ms"` // sum over refused
	StageMS   map[string]float64 `json:"stage_ms"`  // sum per stage
	StageN    map[string]int     `json:"stage_n"`   // count per stage (ran, not skipped)
	Docs      map[string]int     `json:"docs"`      // citations per document
	Pages     map[string]int     `json:"pages"`     // citations per "doc|page"
}

func newTotals() Totals {
	return Totals{StageMS: map[string]float64{}, StageN: map[string]int{}, Docs: map[string]int{}, Pages: map[string]int{}}
}

type file struct {
	Version    int       `json:"version"`
	Since      time.Time `json:"since"`
	Totals     Totals    `json:"totals"`
	Records    []Record  `json:"records"`
	ColdLoadMS float64   `json:"cold_load_ms,omitempty"`
}

// Recorder holds the aggregates in memory and flushes them to a file.
type Recorder struct {
	mu        sync.Mutex
	path      string
	data      file
	dirty     bool
	coldTaken bool // the first LLM call of this process was recorded
}

// Open loads path if it exists; a missing or unreadable file starts fresh.
func Open(path string) *Recorder {
	r := &Recorder{path: path, data: file{Version: 1, Since: time.Now().UTC(), Totals: newTotals()}}
	if b, err := os.ReadFile(path); err == nil {
		var f file
		if json.Unmarshal(b, &f) == nil && f.Version == 1 {
			if f.Totals.StageMS == nil {
				f.Totals = newTotals()
			}
			r.data = f
		} else {
			log.Printf("stats: ignoring unreadable %s", path)
		}
	}
	return r
}

// Add records one question.
func (r *Recorder) Add(rec Record) {
	r.mu.Lock()
	defer r.mu.Unlock()
	t := &r.data.Totals
	t.Questions++
	if rec.Outcome == "answered" {
		t.Answered++
		t.AnswerMS += rec.TotalMS
	} else {
		t.Refused++
		t.RefuseMS += rec.TotalMS
	}
	if rec.Safety {
		t.Safety++
	}
	for name, ms := range rec.Stages {
		t.StageMS[name] += ms
		t.StageN[name]++
	}
	for _, c := range rec.Cited {
		t.Docs[c.Doc]++
		t.Pages[pageKey(c)]++
	}
	// The first LLM call this process makes includes loading the model.
	if llm, ok := rec.Stages["llm"]; ok && !r.coldTaken {
		r.coldTaken = true
		r.data.ColdLoadMS = llm
	}
	r.data.Records = append(r.data.Records, rec)
	if n := len(r.data.Records); n > MaxRecords {
		r.data.Records = append([]Record(nil), r.data.Records[n-MaxRecords:]...)
	}
	r.dirty = true
}

func pageKey(c Ref) string { return c.Doc + "|" + itoa(c.Page) }

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

// Reset clears everything.
func (r *Recorder) Reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.data = file{Version: 1, Since: time.Now().UTC(), Totals: newTotals()}
	r.coldTaken = false
	r.dirty = true
}

// Count is a ranked item.
type Count struct {
	Doc   string `json:"doc"`
	Page  int    `json:"page,omitempty"`
	Count int    `json:"count"`
}

// Usage is the /api/stats usage section.
type Usage struct {
	Since        time.Time          `json:"since"`
	Questions    int                `json:"questions"`
	Answered     int                `json:"answered"`
	Refused      int                `json:"refused"`
	RefusedPct   float64            `json:"refused_pct"`
	Safety       int                `json:"safety"`
	AvgAnswerMS  float64            `json:"avg_answer_ms"`
	AvgRefusalMS float64            `json:"avg_refusal_ms"`
	ColdLoadMS   float64            `json:"cold_load_ms"`
	StageAvgMS   map[string]float64 `json:"stage_avg_ms"`
	TopDocs      []Count            `json:"top_docs"`
	TopPages     []Count            `json:"top_pages"`
	Records      []Record           `json:"records"` // most recent last
}

// Snapshot computes the usage view.
func (r *Recorder) Snapshot() Usage {
	r.mu.Lock()
	defer r.mu.Unlock()
	t := r.data.Totals
	u := Usage{Since: r.data.Since, Questions: t.Questions, Answered: t.Answered, Refused: t.Refused, Safety: t.Safety,
		ColdLoadMS: r.data.ColdLoadMS, StageAvgMS: map[string]float64{}, TopDocs: []Count{}, TopPages: []Count{},
		Records: append([]Record{}, r.data.Records...)}
	if t.Questions > 0 {
		u.RefusedPct = 100 * float64(t.Refused) / float64(t.Questions)
	}
	if t.Answered > 0 {
		u.AvgAnswerMS = t.AnswerMS / float64(t.Answered)
	}
	if t.Refused > 0 {
		u.AvgRefusalMS = t.RefuseMS / float64(t.Refused)
	}
	for name, sum := range t.StageMS {
		if n := t.StageN[name]; n > 0 {
			u.StageAvgMS[name] = sum / float64(n)
		}
	}
	for d, n := range t.Docs {
		u.TopDocs = append(u.TopDocs, Count{Doc: d, Count: n})
	}
	for k, n := range t.Pages {
		var c Ref
		for i := len(k) - 1; i >= 0; i-- {
			if k[i] == '|' {
				c.Doc = k[:i]
				_ = json.Unmarshal([]byte(k[i+1:]), &c.Page)
				break
			}
		}
		u.TopPages = append(u.TopPages, Count{Doc: c.Doc, Page: c.Page, Count: n})
	}
	rank := func(s []Count) []Count {
		sort.Slice(s, func(a, b int) bool {
			if s[a].Count != s[b].Count {
				return s[a].Count > s[b].Count
			}
			if s[a].Doc != s[b].Doc {
				return s[a].Doc < s[b].Doc
			}
			return s[a].Page < s[b].Page
		})
		if len(s) > 10 {
			s = s[:10]
		}
		return s
	}
	u.TopDocs, u.TopPages = rank(u.TopDocs), rank(u.TopPages)
	return u
}

// Flush writes the file if anything changed.
func (r *Recorder) Flush() error {
	r.mu.Lock()
	if !r.dirty {
		r.mu.Unlock()
		return nil
	}
	b, err := json.Marshal(r.data)
	r.dirty = false
	r.mu.Unlock()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(r.path), 0o755); err != nil {
		return err
	}
	tmp := r.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, r.path)
}

// Run flushes every interval and once more when ctx ends.
func (r *Recorder) Run(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			if err := r.Flush(); err != nil {
				log.Printf("stats: %v", err)
			}
			return
		case <-t.C:
			if err := r.Flush(); err != nil {
				log.Printf("stats: %v", err)
			}
		}
	}
}

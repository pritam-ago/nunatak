package stats

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func rec(outcome string, score, total float64, cited ...Ref) Record {
	return Record{Time: time.Now(), Outcome: outcome, Score: score, TotalMS: total,
		Stages: map[string]float64{"search": 10, "llm": total - 10}, Cited: cited}
}

func TestAggregatesAndRollover(t *testing.T) {
	r := Open(filepath.Join(t.TempDir(), "stats.json"))
	r.Add(rec("answered", 0.8, 1500, Ref{"a", 2}, Ref{"a", 2}, Ref{"b", 1}))
	r.Add(rec("answered", 0.7, 2500, Ref{"a", 3}))
	refused := rec("refused", 0.5, 60)
	delete(refused.Stages, "llm")
	r.Add(refused)
	u := r.Snapshot()
	if u.Questions != 3 || u.Answered != 2 || u.Refused != 1 || u.AvgAnswerMS != 2000 || u.AvgRefusalMS != 60 {
		t.Fatalf("usage: %+v", u)
	}
	if u.ColdLoadMS != 1490 {
		t.Fatalf("cold load should be the first LLM call: %v", u.ColdLoadMS)
	}
	if u.TopDocs[0].Doc != "a" || u.TopDocs[0].Count != 3 || u.TopPages[0] != (Count{Doc: "a", Page: 2, Count: 2}) {
		t.Fatalf("ranking: %+v %+v", u.TopDocs, u.TopPages)
	}
	if u.StageAvgMS["llm"] != 1990 || u.StageAvgMS["search"] != 10 {
		t.Fatalf("stage averages: %+v", u.StageAvgMS)
	}
	for i := 0; i < MaxRecords+20; i++ {
		r.Add(rec("answered", 0.8, 1000))
	}
	u = r.Snapshot()
	if len(u.Records) != MaxRecords || u.Questions != 3+MaxRecords+20 {
		t.Fatalf("rollover: %d records, %d questions", len(u.Records), u.Questions)
	}
}

func TestFlushReloadReset(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data", "stats.json")
	r := Open(path)
	r.Add(rec("answered", 0.8, 1500, Ref{"a", 2}))
	if err := r.Flush(); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if strings.Contains(string(b), `"question"`) || strings.Contains(string(b), `"q"`) {
		t.Fatal("stats file must not contain question text fields")
	}
	r2 := Open(path)
	if r2.Snapshot().Questions != 1 {
		t.Fatal("not reloaded")
	}
	r2.Reset()
	if r2.Snapshot().Questions != 0 {
		t.Fatal("not reset")
	}
}

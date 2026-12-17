package answer

import (
	"context"
	"strings"
	"testing"

	"github.com/pritam-ago/nunatak/internal/index"
)

// fakeRetriever returns fixed results. Queries with rewrites get the
// expanded retrieval; filtered queries get the safety retrieval.
type fakeRetriever struct {
	r, expanded, safety index.Retrieval
	queries             []index.Query
}

func (f *fakeRetriever) Retrieve(_ context.Context, q index.Query) (index.Retrieval, error) {
	f.queries = append(f.queries, q)
	switch {
	case q.Filter != nil:
		return f.safety, nil
	case len(q.Rewrites) > 0:
		return f.expanded, nil
	}
	return f.r, nil
}

type fakeLLM struct {
	reply string
	calls int
}

func (f *fakeLLM) Chat(context.Context, string, string) (string, error) {
	f.calls++
	return f.reply, nil
}

type fakeExpander struct{ calls int }

func (f *fakeExpander) Rewrite(context.Context, string) ([]string, error) {
	f.calls++
	return []string{"mineral resource activities"}, nil
}

var testGate = Gate{Floor: 0.60, Pass: 0.70, MinBM25: 1.0}

func retAgree(cos float64) index.Retrieval {
	r := ret(cos)
	r.Signals.Agree, r.Signals.BM25Norm = true, 2
	return r
}

func ret(cos float64) index.Retrieval {
	return index.Retrieval{Results: results(), Signals: index.Signals{TopCosine: cos}, TopCosine: cos}
}

func engine(cos float64, reply string) (*Engine, *fakeLLM) {
	l := &fakeLLM{reply: reply}
	return &Engine{Retriever: &fakeRetriever{r: ret(cos)}, LLM: l, Gate: testGate, TopK: 5}, l
}

func TestGateRules(t *testing.T) {
	cases := []struct {
		s    index.Signals
		pass bool
		rule string
	}{
		{index.Signals{TopCosine: 0.75}, true, "≥ pass"},
		{index.Signals{TopCosine: 0.55, Agree: true, BM25Norm: 9}, false, "floor"},
		{index.Signals{TopCosine: 0.65, Agree: true, BM25Norm: 1.5}, true, "agree"},
		{index.Signals{TopCosine: 0.65, Agree: false, BM25Norm: 5}, false, "disagree"},
		{index.Signals{TopCosine: 0.65, Agree: true, BM25Norm: 0.5}, false, "bm25/term"},
	}
	for _, c := range cases {
		d := testGate.Decide(c.s)
		if d.Pass != c.pass || !strings.Contains(d.Rule, c.rule) {
			t.Errorf("%+v: got pass=%v rule %q", c.s, d.Pass, d.Rule)
		}
	}
}

func TestBorderline(t *testing.T) {
	for cos, want := range map[float64]bool{0.69: true, 0.61: true, 0.59: false, 0.72: false} {
		if got := testGate.Borderline(index.Signals{TopCosine: cos}, 0.10); got != want {
			t.Errorf("Borderline(%.2f) = %v", cos, got)
		}
	}
}

func TestEngineGateSkipsLLM(t *testing.T) {
	e, l := engine(0.40, "should not be called [S1]")
	r, err := e.Ask(context.Background(), "What is the boiling point of diesel?")
	if err != nil {
		t.Fatal(err)
	}
	if !r.Refused || r.Answer != RefusalText || r.RefusalReason != ReasonGate || l.calls != 0 {
		t.Fatalf("gate did not refuse without LLM: %+v calls=%d", r, l.calls)
	}
	if !strings.Contains(r.Gate.Rule, "floor") {
		t.Fatalf("gate rule not reported: %+v", r.Gate)
	}
}

func TestEngineNoGateAblation(t *testing.T) {
	e, l := engine(0.40, "Answer [S1].")
	e.NoGate = true
	r, _ := e.Ask(context.Background(), "q")
	if r.Refused || l.calls != 1 {
		t.Fatalf("NoGate still gated: %+v", r)
	}
}

func TestEngineAnswersWithCitations(t *testing.T) {
	e, _ := engine(0.8, "Only peaceful purposes are allowed [S1].")
	r, _ := e.Ask(context.Background(), "Is military activity allowed?")
	if r.Refused || len(r.Citations) != 1 || r.Citations[0].Doc != "antarctic-treaty" || r.Citations[0].Page != 2 {
		t.Fatalf("bad answer: %+v", r)
	}
}

func TestEngineRejectsUncitedAndInventedSources(t *testing.T) {
	for _, reply := range []string{"Only peaceful purposes are allowed.", "Allowed per [S7]."} {
		e, _ := engine(0.8, reply)
		r, _ := e.Ask(context.Background(), "Is military activity allowed?")
		if !r.Refused || r.Answer != RefusalText || r.RefusalReason != ReasonCitations {
			t.Fatalf("reply %q not rejected: %+v", reply, r)
		}
	}
}

func TestEngineNoCitationCheckAblation(t *testing.T) {
	e, _ := engine(0.8, "Only peaceful purposes are allowed.")
	e.NoCitationCheck = true
	r, _ := e.Ask(context.Background(), "q")
	if r.Refused {
		t.Fatalf("NoCitationCheck still rejected: %+v", r)
	}
}

func TestEngineModelRefusal(t *testing.T) {
	for _, reply := range []string{
		"Not in the library.",
		// Hedged answer: cites loosely related passages, then refuses.
		"Mining is not mentioned. The treaty bans nuclear explosions [S2]. Not in the library.",
	} {
		e, _ := engine(0.8, reply)
		r, _ := e.Ask(context.Background(), "Is mining allowed?")
		if !r.Refused || r.RefusalReason != ReasonModel || r.Answer != RefusalText || len(r.Citations) != 0 {
			t.Fatalf("reply %q: got %+v", reply, r)
		}
	}
}

func TestExpansionOnlyWhenBorderline(t *testing.T) {
	for _, c := range []struct {
		cos   float64
		calls int
	}{{0.65, 1}, {0.40, 0}, {0.80, 0}} {
		x := &fakeExpander{}
		fr := &fakeRetriever{r: ret(c.cos), expanded: retAgree(0.75)}
		e := &Engine{Retriever: fr, LLM: &fakeLLM{reply: "Yes [S1]."}, Gate: testGate, Expander: x, ExpandBand: 0.10}
		r, _ := e.Ask(context.Background(), "Is mining allowed?")
		if x.calls != c.calls {
			t.Fatalf("cos %.2f: expander called %d times, want %d", c.cos, x.calls, c.calls)
		}
		if c.calls == 1 && (r.Refused || len(r.Rewrites) != 1 || !r.Gate.Pass) {
			t.Fatalf("expanded question not answered: %+v", r)
		}
	}
}

func TestParseRewrites(t *testing.T) {
	got := ParseRewrites("1. Are mineral resource activities permitted?\n- \"Is mineral exploitation prohibited?\"\n\nis mining allowed?\nRewrite 3: Mining ban\nextra line", "Is mining allowed?")
	want := []string{"Are mineral resource activities permitted?", "Is mineral exploitation prohibited?", "Mining ban"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("got %q", got)
	}
}

func TestSafetyPassageFromSafetyDocsOnly(t *testing.T) {
	fr := &fakeRetriever{r: ret(0.8), safety: index.Retrieval{
		Results: []index.Result{{Chunk: index.Chunk{Doc: "cold-stress", Page: 2, Text: "Warm the area gradually."}}},
		Signals: index.Signals{TopCosine: 0.78},
	}}
	e := &Engine{Retriever: fr, LLM: &fakeLLM{reply: "Warm slowly [S1]."}, Gate: testGate,
		Safety: &SafetyConfig{Docs: map[string]bool{"cold-stress": true}}}
	r, _ := e.Ask(context.Background(), "How do I treat frostbite?")
	if r.SafetyPassage == nil || r.SafetyPassage.Doc != "cold-stress" || r.SafetyNote != "" {
		t.Fatalf("safety passage: %+v", r)
	}
	q := fr.queries[len(fr.queries)-1]
	if q.Filter == nil || q.Filter(index.Chunk{Doc: "antarctic-treaty"}) || !q.Filter(index.Chunk{Doc: "cold-stress"}) {
		t.Fatal("safety retrieval not restricted to safety documents")
	}
}

func TestSafetyPassageMustPassGate(t *testing.T) {
	fr := &fakeRetriever{r: ret(0.8), safety: index.Retrieval{
		Results: []index.Result{{Chunk: index.Chunk{Doc: "cold-stress", Page: 2, Text: "unrelated"}}},
		Signals: index.Signals{TopCosine: 0.50},
	}}
	e := &Engine{Retriever: fr, LLM: &fakeLLM{reply: "x [S1]."}, Gate: testGate,
		Safety: &SafetyConfig{Docs: map[string]bool{"cold-stress": true}}}
	r, _ := e.Ask(context.Background(), "avalanche beacon search")
	if r.SafetyPassage != nil || r.SafetyNote != NoProcedureNote {
		t.Fatalf("weak safety passage shown: %+v", r)
	}
	// Without any safety documents the note is shown too.
	e.Safety = nil
	r, _ = e.Ask(context.Background(), "avalanche beacon search")
	if r.SafetyPassage != nil || r.SafetyNote != NoProcedureNote {
		t.Fatalf("no-docs case: %+v", r)
	}
}

func TestExpandedQueryNeedsLexicalAgreement(t *testing.T) {
	// Rewrites raise cosine above Pass but the lists disagree: refuse.
	x := &fakeExpander{}
	l := &fakeLLM{reply: "x [S1]."}
	fr := &fakeRetriever{r: ret(0.66), expanded: ret(0.75)}
	e := &Engine{Retriever: fr, LLM: l, Gate: testGate, Expander: x, ExpandBand: 0.10}
	r, _ := e.Ask(context.Background(), "How many stations does India run?")
	if !r.Refused || r.RefusalReason != ReasonGate || l.calls != 0 || x.calls != 1 || !strings.Contains(r.Gate.Rule, "disagree") {
		t.Fatalf("inflated expanded cosine passed: %+v (llm calls %d)", r, l.calls)
	}
}

func TestSafetyQuotesClosestPassage(t *testing.T) {
	fr := &fakeRetriever{r: ret(0.8), safety: index.Retrieval{
		Results: []index.Result{
			{Chunk: index.Chunk{Doc: "cold", Page: 2, Text: "Treat very gently (hypothermia)."}, Cosine: 0.75, RRF: 0.033},
			{Chunk: index.Chunk{Doc: "cold", Page: 5, Text: "Frostbite treatment: rewarm in warm water."}, Cosine: 0.86, RRF: 0.030},
		},
		Signals: index.Signals{TopCosine: 0.86},
	}}
	e := &Engine{Retriever: fr, LLM: &fakeLLM{reply: "x [S1]."}, Gate: testGate,
		Safety: &SafetyConfig{Docs: map[string]bool{"cold": true}}}
	r, _ := e.Ask(context.Background(), "How do I treat frostbite?")
	if r.SafetyPassage == nil || r.SafetyPassage.Page != 5 {
		t.Fatalf("safety box should quote the closest passage: %+v", r.SafetyPassage)
	}
}

func stageNames(r Response) string {
	var parts []string
	for _, s := range r.Stages {
		parts = append(parts, s.Name+":"+s.Status)
	}
	return strings.Join(parts, " ")
}

func TestStagesAnswered(t *testing.T) {
	e, _ := engine(0.8, "Only peaceful purposes [S1].")
	r, _ := e.Ask(context.Background(), "Is military activity allowed?")
	if got := stageNames(r); got != "search:ok gate:pass llm:ok citation_check:pass" {
		t.Fatalf("stages: %s", got)
	}
	if r.GateThreshold != testGate.Pass || r.GateFloor != testGate.Floor || r.Nearest != nil {
		t.Fatalf("thresholds/nearest: %+v", r)
	}
}

func TestStagesRefusedAtGateWithNearest(t *testing.T) {
	e, _ := engine(0.40, "unused")
	r, _ := e.Ask(context.Background(), "diesel?")
	if got := stageNames(r); got != "search:ok gate:fail llm:skipped citation_check:skipped" {
		t.Fatalf("stages: %s", got)
	}
	if r.Stages[1].Detail != "0.40 < 0.60" {
		t.Fatalf("gate detail: %q", r.Stages[1].Detail)
	}
	if len(r.Nearest) != 2 || r.Nearest[0].Doc != "antarctic-treaty" {
		t.Fatalf("nearest: %+v", r.Nearest)
	}
}

func TestStagesExpansionAndSafety(t *testing.T) {
	fr := &fakeRetriever{r: ret(0.65), expanded: retAgree(0.75), safety: index.Retrieval{
		Results: []index.Result{{Chunk: index.Chunk{Doc: "cold", Page: 5, Text: "rewarm"}, Cosine: 0.8}},
		Signals: index.Signals{TopCosine: 0.8},
	}}
	e := &Engine{Retriever: fr, LLM: &fakeLLM{reply: "Yes [S1]."}, Gate: testGate, Expander: &fakeExpander{}, ExpandBand: 0.1,
		Safety: &SafetyConfig{Docs: map[string]bool{"cold": true}}}
	r, _ := e.Ask(context.Background(), "frostbite mining?")
	if got := stageNames(r); got != "search:ok expand:ok gate:pass safety:pass llm:ok citation_check:pass" {
		t.Fatalf("stages: %s", got)
	}
}

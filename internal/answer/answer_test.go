package answer

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/pritam-ago/nunatak/internal/index"
)

func TestParseTags(t *testing.T) {
	cases := map[string][]int{
		"Claims are frozen [S1].":                   {1},
		"A [S2][S1]. B [S2].":                       {2, 1},
		"Both say so [S1, S3].":                     {1, 3},
		"Both say so [S1; S3] and [S4 & S5].":       {1, 3, 4, 5},
		"See [S1, 2].":                              {1, 2},
		"No tags here.":                             nil,
		"Not a tag [Section 1] or [1] or (S1).":     nil,
		"Lower case [s1] is not accepted.":          nil,
		"Spaces are fine [ S12 ] and [S3 and S4].":  {12, 3, 4},
		"Hyphen range [S1-S2] reads both endpoints": {1, 2},
	}
	for in, want := range cases {
		if got := ParseTags(in); !reflect.DeepEqual(got, want) {
			t.Errorf("ParseTags(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestCheckCitations(t *testing.T) {
	if r := CheckCitations("Yes [S1]. Also [S3].", 5); !r.Valid || !reflect.DeepEqual(r.Cited, []int{1, 3}) {
		t.Fatalf("valid answer rejected: %+v", r)
	}
	if r := CheckCitations("Yes, definitely.", 5); r.Valid || !strings.Contains(r.Reason, "no [Sx]") {
		t.Fatalf("uncited answer accepted: %+v", r)
	}
	if r := CheckCitations("Yes [S1] and [S6].", 5); r.Valid || !reflect.DeepEqual(r.Invalid, []int{6}) {
		t.Fatalf("out-of-range citation accepted: %+v", r)
	}
	if r := CheckCitations("Yes [S0].", 5); r.Valid {
		t.Fatalf("S0 accepted: %+v", r)
	}
}

func TestIsRefusal(t *testing.T) {
	for _, s := range []string{"Not in the library.", " not in the library", "**Not in the library.**"} {
		if !IsRefusal(s) {
			t.Errorf("IsRefusal(%q) = false", s)
		}
	}
	if IsRefusal("The treaty was signed in 1959 [S1].") {
		t.Error("answer treated as refusal")
	}
}

func TestIsSafety(t *testing.T) {
	for _, q := range []string{"How do I treat frostbite?", "Someone fell into a CREVASSE", "signs of hypothermia",
		"he is bleeding badly", "suspected CO poisoning in the tent", "stove fire in the hut", "we are injured"} {
		if !IsSafety(q) {
			t.Errorf("IsSafety(%q) = false", q)
		}
	}
	for _, q := range []string{"Who signed the Antarctic Treaty?", "What is a firearm licence?", "contours of the coast"} {
		if IsSafety(q) {
			t.Errorf("IsSafety(%q) = true", q)
		}
	}
}

func results() []index.Result {
	return []index.Result{
		{Chunk: index.Chunk{Doc: "antarctic-treaty", Page: 2, Text: "Antarctica shall be used for peaceful purposes only."}},
		{Chunk: index.Chunk{Doc: "svalbard-treaty", Page: 4, Text: "Ships and nationals enjoy equal fishing rights."}},
	}
}

func TestMapCitations(t *testing.T) {
	got := MapCitations([]int{2, 1, 9}, results())
	want := []Citation{
		{Tag: "S2", Doc: "svalbard-treaty", Page: 4, Text: "Ships and nationals enjoy equal fishing rights."},
		{Tag: "S1", Doc: "antarctic-treaty", Page: 2, Text: "Antarctica shall be used for peaceful purposes only."},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
}

func TestBuildUserPromptLabels(t *testing.T) {
	p := BuildUserPrompt("Is military activity allowed?", results())
	for _, want := range []string{"[S1] (antarctic-treaty, p.2)", "[S2] (svalbard-treaty, p.4)", "Question: Is military activity allowed?"} {
		if !strings.Contains(p, want) {
			t.Errorf("prompt missing %q", want)
		}
	}
}

// --- engine tests with fakes ---

type fakeRetriever struct{ r index.Retrieval }

func (f fakeRetriever) Retrieve(context.Context, string, int) (index.Retrieval, error) {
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

func engine(top float64, reply string) (*Engine, *fakeLLM) {
	l := &fakeLLM{reply: reply}
	return &Engine{
		Retriever: fakeRetriever{index.Retrieval{Results: results(), TopCosine: top}},
		LLM:       l, MinScore: 0.55, TopK: 5,
	}, l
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

func TestEngineSafetyPassage(t *testing.T) {
	e, _ := engine(0.8, "Warm slowly [S1].")
	r, _ := e.Ask(context.Background(), "How do I treat frostbite?")
	if !r.Safety || r.SafetyPassage == nil || r.SafetyPassage.Text != results()[0].Chunk.Text {
		t.Fatalf("safety passage missing: %+v", r)
	}
}

func TestEngineSafetyRefusedShowsNoPassage(t *testing.T) {
	for _, reply := range []string{"Not in the library.", "Warm slowly."} {
		e, _ := engine(0.8, reply)
		r, _ := e.Ask(context.Background(), "How do I treat frostbite?")
		if !r.Safety || !r.Refused || r.SafetyPassage != nil {
			t.Fatalf("reply %q: refused safety answer must not show a passage: %+v", reply, r)
		}
	}
}

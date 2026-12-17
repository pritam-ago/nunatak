package eval

import (
	"context"
	"strings"
	"testing"

	"github.com/pritam-ago/nunatak/internal/answer"
)

func TestScore(t *testing.T) {
	q := Question{Q: "x", Expect: "answer", Doc: "antarctic-treaty", Page: 3}
	cited := func(doc string, page int) answer.Response {
		return answer.Response{Citations: []answer.Citation{{Tag: "S1", Doc: doc, Page: page}}}
	}
	if ok, _ := Score(q, cited("antarctic-treaty", 4)); !ok {
		t.Error("page within ±1 should pass")
	}
	if ok, _ := Score(q, cited("antarctic-treaty", 5)); ok {
		t.Error("page 2 away should fail")
	}
	if ok, _ := Score(q, cited("svalbard-treaty", 3)); ok {
		t.Error("wrong doc should fail")
	}
	if ok, _ := Score(q, answer.Response{Refused: true}); ok {
		t.Error("refusal of answerable question should fail")
	}
	r := Question{Q: "y", Expect: "refuse"}
	if ok, _ := Score(r, answer.Response{Refused: true}); !ok {
		t.Error("refusal should pass")
	}
}

type stubAsker map[string]answer.Response

func (s stubAsker) Ask(_ context.Context, q string) (answer.Response, error) { return s[q], nil }

func TestRunReport(t *testing.T) {
	qs := []Question{
		{Q: "a", Expect: "answer", Doc: "d", Page: 1},
		{Q: "b", Expect: "refuse"},
	}
	a := stubAsker{
		"a": {LatencyMS: 100, Citations: []answer.Citation{{Doc: "d", Page: 2}}},
		"b": {LatencyMS: 300, Refused: true, RefusalReason: "gate"},
	}
	rep := Run(context.Background(), a, qs, nil)
	if rep.AnswerableCorrect != 1 || rep.RefuseCorrect != 1 || rep.AvgLatencyMS != 200 {
		t.Fatalf("report: %+v", rep)
	}
	if md := rep.Markdown(""); !strings.Contains(md, "| Refusals correct | 1/1 |") {
		t.Fatalf("markdown:\n%s", md)
	}
}

func TestScoreGroups(t *testing.T) {
	q := Question{Q: "x", Expect: "answer", Doc: "a", Page: 5, Alt: []Ref{{Doc: "b", Page: 5}},
		Also: []Ref{{Doc: "c", Page: 1}}}
	cite := func(refs ...Ref) answer.Response {
		var cs []answer.Citation
		for _, r := range refs {
			cs = append(cs, answer.Citation{Doc: r.Doc, Page: r.Page})
		}
		return answer.Response{Citations: cs}
	}
	if ok, _ := Score(q, cite(Ref{"b", 5}, Ref{"c", 1})); !ok {
		t.Error("alternative page plus the also page should pass")
	}
	if ok, _ := Score(q, cite(Ref{"a", 5})); ok {
		t.Error("missing the also page should fail")
	}
	if c, n := CitationAccuracy(q, cite(Ref{"a", 5}, Ref{"z", 9})); c != 1 || n != 2 {
		t.Errorf("citation accuracy %d/%d", c, n)
	}
}

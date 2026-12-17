package answer

import (
	"context"
	"regexp"
	"strings"

	"github.com/pritam-ago/nunatak/internal/llm"
)

// MaxRewrites is how many rewrites query expansion asks for.
const MaxRewrites = 3

const expandPrompt = `You help search a small library of polar documents: international treaties
(the Svalbard Treaty, the Antarctic Treaty and its Environmental Protocol) and field safety guidance.
Rewrite the user's question 3 ways, using the formal vocabulary such documents use
(for example "mining" -> "mineral resource activities", "army" -> "military personnel",
"rubbish" -> "waste disposal", "frozen fingers" -> "frostbite").
Keep each rewrite short (under 20 words) and keep the meaning. Do not answer the question.
Reply with exactly 3 lines, one rewrite per line, with no numbering and no other text.`

// LLMExpander asks the local chat model for rewrites.
type LLMExpander struct {
	LLM llm.Chatter
}

// NewLLMExpander returns an expander that uses chat.
func NewLLMExpander(chat llm.Chatter) *LLMExpander { return &LLMExpander{LLM: chat} }

// Rewrite implements Expander.
func (x *LLMExpander) Rewrite(ctx context.Context, question string) ([]string, error) {
	raw, err := x.LLM.Chat(ctx, expandPrompt, question)
	if err != nil {
		return nil, err
	}
	return ParseRewrites(raw, question), nil
}

var listMarker = regexp.MustCompile(`(?i)^\s*(?:[-*•]|\d+[.)]|rewrite\s*\d*:)\s*`)

// ParseRewrites extracts up to MaxRewrites distinct, non-empty lines,
// stripping list markers and quotes and skipping copies of the question.
func ParseRewrites(raw, question string) []string {
	seen := map[string]bool{strings.ToLower(strings.TrimSpace(question)): true}
	var out []string
	for _, line := range strings.Split(raw, "\n") {
		line = listMarker.ReplaceAllString(strings.TrimSpace(line), "")
		line = strings.Trim(line, " \"'`")
		if line == "" || len(line) > 200 {
			continue
		}
		key := strings.ToLower(line)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, line)
		if len(out) == MaxRewrites {
			break
		}
	}
	return out
}

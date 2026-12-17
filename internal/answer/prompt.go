package answer

import (
	"fmt"
	"strings"

	"github.com/pritam-ago/nunatak/internal/index"
)

// SystemPrompt constrains the model to the provided sources.
const SystemPrompt = `You are Nunatak, an offline reference assistant for polar field teams.
Answer the question using ONLY the numbered sources below. Do not use outside knowledge.
After every sentence, cite the source(s) that support it with tags like [S1] or [S2][S3].
Only cite tags that appear in the sources list.
The question may use everyday words for what the sources say formally (for example "nuke" for
nuclear explosion, "army" for military personnel, "mining" for mineral resource activities):
answer if the sources cover the meaning, even when the wording differs.
If the sources do not contain the answer, reply with exactly: Not in the library.
Keep the answer short and plain: at most four sentences.`

// SourceLabel is how a source is introduced in the prompt: "[S1] (doc, p.N)".
func SourceLabel(n int, c index.Chunk) string {
	return fmt.Sprintf("[%s] (%s, p.%d)", Tag(n), c.Doc, c.Page)
}

// BuildUserPrompt lists the sources, then the question.
func BuildUserPrompt(question string, results []index.Result) string {
	var b strings.Builder
	b.WriteString("Sources:\n\n")
	for i, r := range results {
		b.WriteString(SourceLabel(i+1, r.Chunk))
		b.WriteByte('\n')
		b.WriteString(r.Chunk.Text)
		b.WriteString("\n\n")
	}
	b.WriteString("Question: ")
	b.WriteString(strings.TrimSpace(question))
	b.WriteString("\n\nAnswer from the sources only, citing [Sx] after each sentence, or reply exactly: Not in the library.")
	return b.String()
}

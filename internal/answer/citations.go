package answer

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// RefusalText is the exact reply when the library cannot answer.
const RefusalText = "Not in the library."

// bracketGroup finds bracketed source references: [S1], [S1, S2], [S1][S3],
// [S1; S2], [S1 and S2]; [S1-S2] is read as S1 and S2 only.
var (
	bracketGroup = regexp.MustCompile(`\[\s*S\d+(?:\s*(?:[,;&-]|and)\s*(?:and\s+)?S?\d+)*\s*\]`)
	tagNumber    = regexp.MustCompile(`\d+`)
)

// Tag formats a 1-based source number as "S<n>".
func Tag(n int) string { return fmt.Sprintf("S%d", n) }

// ParseTags returns the source numbers cited in text, in order of first
// appearance, without duplicates.
func ParseTags(text string) []int {
	var out []int
	seen := map[int]bool{}
	for _, g := range bracketGroup.FindAllString(text, -1) {
		for _, num := range tagNumber.FindAllString(g, -1) {
			n, err := strconv.Atoi(num)
			if err != nil || seen[n] {
				continue
			}
			seen[n] = true
			out = append(out, n)
		}
	}
	return out
}

// CheckResult is the outcome of validating a model's citations.
type CheckResult struct {
	Valid   bool
	Cited   []int  // valid source numbers, in order of first appearance
	Invalid []int  // numbers outside 1..numSources
	Reason  string // why the answer was rejected, if it was
}

// CheckCitations accepts an answer only if it cites at least one source and
// every cited source is one of the numSources provided.
func CheckCitations(answer string, numSources int) CheckResult {
	var r CheckResult
	for _, n := range ParseTags(answer) {
		if n >= 1 && n <= numSources {
			r.Cited = append(r.Cited, n)
		} else {
			r.Invalid = append(r.Invalid, n)
		}
	}
	switch {
	case len(r.Invalid) > 0:
		r.Reason = fmt.Sprintf("cites source(s) that were not provided: %v", r.Invalid)
	case len(r.Cited) == 0:
		r.Reason = "answer has no [Sx] citation"
	default:
		r.Valid = true
	}
	return r
}

// IsRefusal reports whether the model declined to answer. A reply that
// says "Not in the library" anywhere counts, even after some cited text:
// the model is saying the sources do not answer the question, and partial
// answers padded with loosely related citations are not trustworthy.
func IsRefusal(answer string) bool {
	return strings.Contains(strings.ToLower(answer), "not in the library")
}

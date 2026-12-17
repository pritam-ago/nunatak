package index

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
)

// Synonyms expand BM25 queries with the documents' formal vocabulary, e.g.
// "mining" also searches "mineral resource activities". The file is a JSON
// object from a word or phrase to one or more expansions:
//
//	{"mining": ["mineral resource activities", "mineral resources"]}
type Synonyms struct {
	rules []synRule
}

type synRule struct {
	key    []string // tokenised key phrase
	expand []string // tokens to add
}

// LoadSynonyms reads a synonyms file. A missing file is not an error.
func LoadSynonyms(path string) (*Synonyms, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var raw map[string][]string
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parse synonyms %s: %w (expected {\"word\": [\"expansion\", ...]})", path, err)
	}
	return NewSynonyms(raw), nil
}

// NewSynonyms builds rules from a word/phrase → expansions map.
func NewSynonyms(raw map[string][]string) *Synonyms {
	keys := make([]string, 0, len(raw))
	for k := range raw {
		keys = append(keys, k)
	}
	sort.Strings(keys) // deterministic expansion order
	s := &Synonyms{}
	for _, k := range keys {
		key := Tokenize(k)
		if len(key) == 0 {
			continue
		}
		var exp []string
		for _, e := range raw[k] {
			exp = append(exp, Tokenize(e)...)
		}
		s.rules = append(s.rules, synRule{key: key, expand: exp})
	}
	return s
}

// Len is the number of rules.
func (s *Synonyms) Len() int {
	if s == nil {
		return 0
	}
	return len(s.rules)
}

// Expand returns the tokens plus the expansion of every rule whose key
// phrase appears in them. A nil *Synonyms returns the tokens unchanged.
func (s *Synonyms) Expand(tokens []string) []string {
	if s == nil || len(tokens) == 0 {
		return tokens
	}
	out := append([]string(nil), tokens...)
	for _, r := range s.rules {
		if containsSeq(tokens, r.key) {
			out = append(out, r.expand...)
		}
	}
	return out
}

func containsSeq(toks, seq []string) bool {
	if len(seq) > len(toks) {
		return false
	}
	for i := 0; i+len(seq) <= len(toks); i++ {
		if strings.Join(toks[i:i+len(seq)], " ") == strings.Join(seq, " ") {
			return true
		}
	}
	return false
}

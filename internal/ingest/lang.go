package ingest

import (
	"strings"
)

// FilterLanguage keeps only the sentences of each page that look like the
// given language. Only "en" is supported; any other value is a no-op.
func FilterLanguage(pages []Page, lang string) []Page {
	if lang != "en" {
		return pages
	}
	out := make([]Page, 0, len(pages))
	for _, p := range pages {
		text := EnglishOnly(p.Text)
		if strings.TrimSpace(text) != "" {
			out = append(out, Page{Number: p.Number, Text: text})
		}
	}
	return out
}

// EnglishOnly drops sentences that look non-English, keeping paragraph
// breaks. A sentence is dropped if it contains a letter used in Turkish but
// not in English (ğ ı ş İ Ş Ğ ç ö ü Ç Ö Ü), or if its stopwords are mostly
// Turkish rather than English. Sentences with no stopwords at all (headings,
// numbers) are kept.
func EnglishOnly(text string) string {
	paras := strings.Split(Normalize(text), "\n\n")
	var keep []string
	for _, para := range paras {
		var sents []string
		for _, s := range sentences(para) {
			if LooksEnglish(s) {
				sents = append(sents, s)
			}
		}
		if len(sents) > 0 {
			keep = append(keep, strings.Join(sents, " "))
		}
	}
	return strings.Join(keep, "\n\n")
}

const nonEnglishLetters = "ğıışİŞĞçöüÇÖÜâÂîÎ"

var (
	enStop = toSet(`the of and to in a is be shall by for with as on that this or any which are from at it all their such its
		an have has not other may will these those under between each party parties`)
	trStop = toSet(`ve ile bir bu da de için olarak veya olan her ya gibi daha kadar sonra tüm üzerinde ki ise
		olacak olacaktır edilen eden ait dair göre ancak ayrıca hiçbir madde taraflar`)
)

func toSet(words string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(words) {
		m[w] = true
	}
	return m
}

// LooksEnglish classifies one sentence.
func LooksEnglish(s string) bool {
	if strings.ContainsAny(s, nonEnglishLetters) {
		return false
	}
	var en, tr int
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !(r >= 'a' && r <= 'z') && r <= 127
	}) {
		if enStop[w] {
			en++
		}
		if trStop[w] {
			tr++
		}
	}
	return tr <= en
}

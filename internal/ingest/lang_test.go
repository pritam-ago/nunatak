package ingest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLooksEnglish(t *testing.T) {
	en := []string{
		"Article 1: The High Contracting Parties undertake to recognize the full and absolute sovereignty of Norway.",
		"Norway shall be free to maintain, take or decree suitable measures.",
		"ARTICLE IV", "1920.",
	}
	tr := []string{
		"Madde 1: Yüksek Akit Taraflar, işbu Antlaşmanın hükümlerine tâbi olarak, Norveç’in tam ve mutlak egemenliğini tanımayı taahhüt ederler.",
		"Bu kişiler, her iki durumda, bu Madde de belirtilen koşullara uygun olarak tabi olacaktır.",
		"Madde 6 ve 7 hükümlerine uygun olarak hakları tanınmış olan arazilerde bulunanlar.",
	}
	for _, s := range en {
		if !LooksEnglish(s) {
			t.Errorf("English sentence dropped: %q", s)
		}
	}
	for _, s := range tr {
		if LooksEnglish(s) {
			t.Errorf("Turkish sentence kept: %q", s)
		}
	}
}

func TestEnglishOnlyMixedPage(t *testing.T) {
	page := "Madde\n1\n:\nYüksek\nAkit\nTaraflar\nNorveç’in\negemenliğini\ntanımayı\ntaahhüt\nederler.\nArticle\n1\n:\nThe\nHigh\nContracting\nParties\nundertake\nto\nrecognize\nthe\nsovereignty\nof\nNorway."
	got := EnglishOnly(page)
	if got != "Article 1: The High Contracting Parties undertake to recognize the sovereignty of Norway." {
		t.Fatalf("got %q", got)
	}
}

func TestFilterLanguageOnSvalbardPDF(t *testing.T) {
	path := filepath.Join("..", "..", "library", "svalbard-treaty.pdf")
	if _, err := os.Stat(path); err != nil {
		t.Skip("library/svalbard-treaty.pdf not present")
	}
	pages, err := ExtractPages(path)
	if err != nil {
		t.Fatal(err)
	}
	en := FilterLanguage(pages, "en")
	var all strings.Builder
	for _, p := range en {
		all.WriteString(p.Text + "\n")
	}
	text := all.String()
	for _, want := range []string{"full and absolute sovereignty of Norway", "naval base"} {
		if !strings.Contains(text, want) {
			t.Errorf("English text lost: %q", want)
		}
	}
	for _, bad := range []string{"Madde", "Taraflar", "egemenliğini"} {
		if strings.Contains(text, bad) {
			t.Errorf("Turkish text kept: %q", bad)
		}
	}
	if FilterLanguage(pages, "")[0].Text != pages[0].Text {
		t.Error("empty lang must not filter")
	}
}

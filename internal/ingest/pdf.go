// Package ingest turns PDFs into page texts and page texts into chunks.
package ingest

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/ledongthuc/pdf"
)

// Page is the extracted text of one PDF page.
type Page struct {
	Number int // 1-based
	Text   string
}

// ListPDFs returns the PDF files directly inside dir, sorted by name.
func ListPDFs(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read library folder %s: %w", dir, err)
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".pdf") {
			continue
		}
		out = append(out, filepath.Join(dir, e.Name()))
	}
	sort.Strings(out)
	return out, nil
}

// DocName is the file name without its extension.
func DocName(path string) string {
	base := filepath.Base(path)
	return strings.TrimSuffix(base, filepath.Ext(base))
}

// ExtractPages reads every page of a PDF. Pages that fail to parse, or that
// hold no text, are logged and skipped; a bad page never aborts the file.
// An error is returned only if the file itself cannot be opened.
func ExtractPages(path string) (pages []Page, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("open %s: malformed PDF: %v", path, r)
		}
	}()
	f, r, err := pdf.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	defer f.Close()

	name := filepath.Base(path)
	n := r.NumPage()
	for i := 1; i <= n; i++ {
		text, perr := pageText(r, i)
		if perr != nil {
			log.Printf("ingest: %s page %d skipped: %v", name, i, perr)
			continue
		}
		if strings.TrimSpace(text) == "" {
			log.Printf("ingest: %s page %d has no extractable text (scanned image?), skipped", name, i)
			continue
		}
		pages = append(pages, Page{Number: i, Text: text})
	}
	return pages, nil
}

// pageText extracts one page in content-stream order, which keeps
// multi-column and bilingual layouts readable. Panics become errors.
func pageText(r *pdf.Reader, num int) (text string, err error) {
	defer func() {
		if rec := recover(); rec != nil {
			err = fmt.Errorf("panic while parsing: %v", rec)
		}
	}()
	p := r.Page(num)
	if p.V.IsNull() {
		return "", fmt.Errorf("page not found")
	}
	text, err = p.GetPlainText(nil)
	if err != nil {
		return "", err
	}
	return fixGlyphs(p, text), nil
}

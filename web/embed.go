// Package web holds the single-page UI, embedded into the binary so the
// app needs no files or network at run time.
package web

import "embed"

// FS holds the page, styles, scripts, fonts and suggested questions.
// DESIGN.md is documentation and is not served.
//
//go:embed index.html suggestions.json css js fonts
var FS embed.FS

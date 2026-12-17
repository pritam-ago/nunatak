// Package web holds the single-page UI, embedded into the binary so the
// app needs no files or network at run time.
package web

import "embed"

// FS holds index.html, app.js and style.css.
//
//go:embed index.html app.js style.css
var FS embed.FS

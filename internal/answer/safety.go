package answer

import "regexp"

// safetyPattern matches questions about emergencies. Stems catch plurals and
// verb forms ("injured", "bleeding", "avalanches").
var safetyPattern = regexp.MustCompile(`(?i)\b(` +
	`frostbit\w*|hypotherm\w*|injur\w*|fires?|emergenc\w*|avalanche\w*|crevasse\w*|` +
	`bleed\w*|unconscious\w*|co poisoning|carbon monoxide)\b`)

// IsSafety reports whether a question should trigger safety mode.
func IsSafety(question string) bool {
	return safetyPattern.MatchString(question)
}

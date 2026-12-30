package core

import (
	"bytes"
	"regexp"
	"slices"
)

const mask = "[redacted]"

// Color codes may stand between a name and its value.
const color = `(?:\x1b\[[0-9;]*m)*`

// secretName matches the name of a setting that holds a secret, up to its value.
const secretName = `(?i)([A-Za-z0-9_.-]*(?:password|passwd|passphrase|pwd|secret|token|api[_-]?key|access[_-]?key|private[_-]?key|credential)\\*["']?` +
	color + `\s*[=:]\s*` + color + `)`

var secretHints = []string{"passw", "passphrase", "pwd", "secret", "token", "key", "credential"}

type rule struct {
	// A line without any of these, in lower case, cannot match. Looking for them is
	// much faster than running the pattern.
	hints       [][]byte
	pattern     *regexp.Regexp
	replacement []byte
}

var defaultRules = []rule{
	// Tokens with a known shape.
	replace(`eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]*`, mask, "eyj"),
	replace(`\b(?:AKIA|ASIA)[A-Z0-9]{16}\b`, mask, "akia", "asia"),
	replace(`\b(?:gh[pousr]_[A-Za-z0-9]{30,}|github_pat_[A-Za-z0-9_]{30,}|glpat-[A-Za-z0-9_-]{20,}|npm_[A-Za-z0-9]{30,})`, mask, "ghp_", "gho_", "ghu_", "ghs_", "ghr_", "github_pat_", "glpat-", "npm_"),
	replace(`\bxox[abeoprs]-[A-Za-z0-9-]{10,}`, mask, "xox"),
	replace(`\bAIza[A-Za-z0-9_-]{35}`, mask, "aiza"),
	replace(`\b[rs]k_(?:live|test)_[A-Za-z0-9]{16,}`, mask, "k_live_", "k_test_"),
	replace(`\bsk-[A-Za-z0-9_-]{20,}`, mask, "sk-"),
	// Authorization: Bearer x, Basic x
	replace(`(?i)\b(bearer|basic)(\s+)[A-Za-z0-9._~+/=-]{8,}`, "${1}${2}"+mask, "bearer", "basic"),
	// https://user:password@host
	replace(`([A-Za-z][A-Za-z0-9+.-]*://[^\s:/@"']*:)[^\s/@"']+@`, "${1}"+mask+"@", "://"),
	// "client_secret": "x", also escaped inside a string. The quotes stay, so that a
	// JSON line is still JSON.
	replace(secretName+`(\\*")(?:[^"\\]|\\[^"])*\\*"`, "${1}${2}"+mask+"${2}", secretHints...),
	// password=x, DB_PASSWORD: x
	replace(secretName+`(?:'[^']*'|[^\s,;&}"'\\\x1b[][^\s,;&}"'\\\x1b]*)`, "${1}"+mask, secretHints...),
}

func replace(pattern, replacement string, hints ...string) rule {
	r := rule{pattern: regexp.MustCompile(pattern), replacement: []byte(replacement)}
	for _, hint := range hints {
		r.hints = append(r.hints, []byte(hint))
	}
	return r
}

type patternRedactor struct{}

// DefaultRedactor masks common tokens and passwords. It is a safety net and will
// miss secrets that look like ordinary text. Access control is the protection.
func DefaultRedactor() Redactor { return patternRedactor{} }

func (patternRedactor) Redact(line []byte) []byte {
	lower := bytes.ToLower(line)
	for _, rule := range defaultRules {
		if slices.ContainsFunc(rule.hints, func(hint []byte) bool { return bytes.Contains(lower, hint) }) {
			line = rule.pattern.ReplaceAll(line, rule.replacement)
		}
	}
	return line
}

// NoRedaction leaves lines unchanged.
func NoRedaction() Redactor { return noRedactor{} }

type noRedactor struct{}

func (noRedactor) Redact(line []byte) []byte { return line }

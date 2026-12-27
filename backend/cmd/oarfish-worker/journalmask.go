package main

// Masking of log lines (ADR 0027 point 6, ORB-LOG-002). It runs in the worker,
// before a line leaves it. It is a best effort: a secret in a form that no rule
// knows stays visible.

import (
	"regexp"
	"strings"
)

// masked stands where a value was taken out.
const masked = "••••••"

var (
	// A private key block, to its end or to the end of the entry.
	maskPEM = regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?(-----END [A-Z0-9 ]*PRIVATE KEY-----|$)`)
	// Credentials inside an address.
	maskURLUser = regexp.MustCompile(`([A-Za-z][A-Za-z0-9+.-]*://)[^/\s"'@]+@`)
	// Sign-in links: whoever has the address can use it.
	maskSignIn = regexp.MustCompile(`https?://(login\.[^\s"']+|[^\s"'?#]+/(a|invite|signin|sign-in|login|auth|reset|verify|activate)/)[^\s"']+`)
	// The value of an Authorization header, with its scheme.
	maskAuthorization = regexp.MustCompile(`(?i)(authorization["']?\s*[:=]\s*["']?)((bearer|basic|token|digest)\s+)?[^\s"',;]+`)
	maskBearer        = regexp.MustCompile(`(?i)\b(bearer\s+)[A-Za-z0-9._~+/=-]{8,}`)
	// A value after a name that says it is secret: name=value, name: value,
	// "name": "value".
	maskNamed = regexp.MustCompile(`(?i)([A-Za-z0-9_.-]*(password|passwd|passphrase|passcode|pwd|token|secret|key|psk|cookie|credential|authorization)s?["']?\s*[:=]\s*)("[^"]*"|'[^']*'|[^\s"',;&]+)`)
	// An option of a command line with its value after a space.
	maskOption = regexp.MustCompile(`(?i)(--?[a-z-]*(password|passwd|passphrase|token|secret|authkey|auth-key|api-key|psk)[ =])("[^"]*"|'[^']*'|\S+)`)
	// Tokens with a known beginning, and signed web tokens.
	maskPrefix = regexp.MustCompile(`\b(ghp_|gho_|ghu_|ghs_|ghr_|github_pat_|glpat-|sk-|tskey-|xoxa-|xoxb-|xoxp-|AKIA|AIza|eyJ)[A-Za-z0-9_.+/=-]{8,}`)
	// Candidates for long random strings; looksRandom decides.
	maskLong = regexp.MustCompile(`[A-Za-z0-9+/_=-]{32,}`)
	uuidForm = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	hexForm  = regexp.MustCompile(`^[0-9a-fA-F]+$`)
)

// looksRandom is true for a hexadecimal string, and for one that mixes upper
// case, lower case and digits. Words, unit names and UUIDs are not.
func looksRandom(s string) bool {
	if len(s) < 32 || uuidForm.MatchString(s) {
		return false
	}
	if hexForm.MatchString(s) {
		return true
	}
	return strings.ContainsAny(s, "0123456789") && strings.ContainsAny(s, "abcdefghijklmnopqrstuvwxyz") &&
		strings.ContainsAny(s, "ABCDEFGHIJKLMNOPQRSTUVWXYZ")
}

func maskLongString(s string) string {
	// Base64 holds "/" too; its "+" or "=" tells it from a path.
	if strings.ContainsAny(s, "+=") && !strings.HasPrefix(s, "/") && looksRandom(s) {
		return masked
	}
	parts := strings.Split(s, "/")
	for i, p := range parts {
		// name=value: the value is looked at on its own.
		if _, v, ok := strings.Cut(p, "="); ok && looksRandom(v) {
			parts[i] = strings.TrimSuffix(p, v) + masked
		} else if looksRandom(p) {
			parts[i] = masked
		}
	}
	return strings.Join(parts, "/")
}

// maskMessage takes the secrets it knows out of a message and says whether it
// took something.
func maskMessage(s string) (string, bool) {
	out := maskPEM.ReplaceAllString(s, masked)
	out = maskURLUser.ReplaceAllString(out, "${1}"+masked+"@")
	out = maskSignIn.ReplaceAllString(out, masked)
	out = maskAuthorization.ReplaceAllString(out, "${1}"+masked)
	out = maskBearer.ReplaceAllString(out, "${1}"+masked)
	out = maskOption.ReplaceAllString(out, "${1}"+masked)
	out = maskNamed.ReplaceAllString(out, "${1}"+masked)
	out = maskPrefix.ReplaceAllString(out, masked)
	out = maskLong.ReplaceAllStringFunc(out, maskLongString)
	return out, out != s
}

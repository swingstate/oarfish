package server

import (
	"html"
	"net/http"
	"strings"
)

// The page a browser gets for a Host name that is refused (ADR 0012 N5, N7 item
// 5). It names the addresses that work now and nothing the request sent. Its
// texts are fixed here in both languages, with the same keys; the page has no
// script and loads nothing.
var hostPageTexts = map[string]map[string]string{
	"de": {
		"title":    "Oarfish: falsche Adresse",
		"message":  "Oarfish antwortet nur auf seine eigenen Adressen. Diese Adresse gehört nicht dazu.",
		"works":    "Öffnen Sie eine dieser Adressen:",
		"tunnel":   "Von einem anderen Rechner aus können Sie auch einen SSH-Tunnel zur Loopback-Adresse nutzen.",
		"language": "de",
	},
	"en": {
		"title":    "Oarfish: wrong address",
		"message":  "Oarfish answers only to its own addresses. This address is not one of them.",
		"works":    "Open one of these addresses:",
		"tunnel":   "From another computer you can also use an SSH tunnel to the loopback address.",
		"language": "en",
	},
}

// wantsPage is true for a page load: a GET that is not an API call and asks
// for HTML. Everything else gets the typed error.
func wantsPage(r *http.Request) bool {
	if r.Method != http.MethodGet || strings.HasPrefix(r.URL.Path, "/api/") {
		return false
	}
	return strings.Contains(r.Header.Get("Accept"), "text/html")
}

// pageLang is German when the browser prefers it, English otherwise.
func pageLang(r *http.Request) string {
	al := strings.ToLower(strings.TrimSpace(r.Header.Get("Accept-Language")))
	if strings.HasPrefix(al, "de") {
		return "de"
	}
	return "en"
}

func writeHostPage(w http.ResponseWriter, r *http.Request, cfg config) {
	tx := hostPageTexts[pageLang(r)]
	var b strings.Builder
	b.WriteString("<!doctype html><html lang=\"" + tx["language"] + "\"><head><meta charset=\"utf-8\"><meta name=\"viewport\" content=\"width=device-width\"><title>")
	b.WriteString(html.EscapeString(tx["title"]) + "</title></head><body><main><h1>" + html.EscapeString(tx["title"]) + "</h1><p>")
	b.WriteString(html.EscapeString(tx["message"]) + "</p><p>" + html.EscapeString(tx["works"]) + "</p><ul>")
	for _, a := range worksAt(r, cfg) {
		b.WriteString("<li>" + html.EscapeString(a) + "</li>")
	}
	b.WriteString("</ul>")
	if lanOf(r) == nil {
		b.WriteString("<p>" + html.EscapeString(tx["tunnel"]) + "</p>")
	}
	b.WriteString("</main></body></html>")
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'")
	h.Set("Vary", "Accept, Accept-Language")
	w.WriteHeader(http.StatusForbidden)
	_, _ = w.Write([]byte(b.String()))
}

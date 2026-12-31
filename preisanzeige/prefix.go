package main

import (
	"net"
	"net/http"
	"regexp"
)

var prefixRe = regexp.MustCompile(`^/[A-Za-z0-9_-]{1,40}$`)

// fwdPrefix liefert das Pfad-Präfix, unter dem nginx diesen Dienst
// veröffentlicht (Header X-Forwarded-Prefix, z.B. "/preisanzeige"), damit
// absolute Links der Seiten auch hinter dem Proxy stimmen. Der Header zählt
// nur, wenn die Anfrage vom lokalen Rechner kommt (nginx) und das Präfix
// harmlos aussieht – sonst "".
func fwdPrefix(r *http.Request) string {
	p := r.Header.Get("X-Forwarded-Prefix")
	if p == "" || !prefixRe.MatchString(p) {
		return ""
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return ""
	}
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		return ""
	}
	return p
}

package util

import (
	"net/url"
	"strings"
)

// SameServer reports whether credentials for base can also be sent to u.
// Like net/http, subdomains are allowed. The port can differ, but HTTPS can't be downgraded to HTTP.
func SameServer(base, u *url.URL) bool {
	host, baseHost := strings.ToLower(u.Hostname()), strings.ToLower(base.Hostname())
	return (host == baseHost || strings.HasSuffix(host, "."+baseHost)) &&
		(u.Scheme == "https" || (u.Scheme == "http" && base.Scheme == "http"))
}

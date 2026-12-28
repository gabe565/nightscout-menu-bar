package util

import "net/url"

// SameServer reports whether credentials for base can also be sent to u.
// The port can differ, but HTTPS can't be downgraded to HTTP.
func SameServer(base, u *url.URL) bool {
	return u.Hostname() == base.Hostname() &&
		(u.Scheme == "https" || (u.Scheme == "http" && base.Scheme == "http"))
}

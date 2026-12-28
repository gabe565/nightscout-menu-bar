package util

import (
	"errors"
	"net/http"
	"runtime"
	"strings"

	"gabe565.com/utils/httpx"
)

var (
	ErrTooManyRedirects = errors.New("stopped after 10 redirects")
	ErrUnsafeRedirect   = errors.New("refusing to send credentials to another server")
)

// CheckRedirect is an [http.Client] redirect policy which only sends credentials to the original
// server. net/http already does this for standard headers, but not for Api-Secret or request bodies.
func CheckRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return ErrTooManyRedirects
	}
	if SameServer(via[0].URL, req.URL) {
		return nil
	}
	if req.Method != http.MethodGet && req.Method != http.MethodHead {
		return ErrUnsafeRedirect
	}
	req.Header.Del("Api-Secret")
	req.Header.Del("Authorization")
	return nil
}

func NewUserAgentTransport(name, version string) *httpx.UserAgentTransport {
	var ua strings.Builder
	ua.WriteString(name)
	ua.WriteRune('/')
	commit := strings.TrimPrefix(GetCommit(), "*")
	if version != "" {
		ua.WriteString(version)
		if commit != "" {
			ua.WriteRune('-')
			ua.WriteString(commit)
		}
	} else if commit != "" {
		ua.WriteString(commit)
	}
	ua.WriteString(" (" + runtime.GOOS + "/" + runtime.GOARCH + ")")

	return httpx.NewUserAgentTransport(nil, ua.String())
}

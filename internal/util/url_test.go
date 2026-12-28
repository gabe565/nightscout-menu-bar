package util

import (
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSameServer(t *testing.T) {
	t.Parallel()
	tests := []struct {
		base, u string
		want    bool
	}{
		{"https://example.com", "https://example.com/token", true},
		{"http://example.com", "https://example.com/token", true},
		{"http://example.com:1337", "http://example.com/token", true},
		{"https://example.com", "http://example.com/token", false},
		{"https://example.com", "https://example.org/token", false},
		{"https://example.com", "https://www.example.com/token", true},
		{"https://example.com", "https://EXAMPLE.com/token", true},
		{"https://example.com", "https://notexample.com/token", false},
		{"https://example.com", "https://example.com.example.org/token", false},
		{"https://example.com", "https://example.com@example.org/token", false},
		{"http://example.com", "ftp://example.com/token", false},
	}
	for _, tt := range tests {
		t.Run(tt.base+" to "+tt.u, func(t *testing.T) {
			t.Parallel()
			base, err := url.Parse(tt.base)
			require.NoError(t, err)
			u, err := url.Parse(tt.u)
			require.NoError(t, err)
			assert.Equal(t, tt.want, SameServer(base, u))
		})
	}
}

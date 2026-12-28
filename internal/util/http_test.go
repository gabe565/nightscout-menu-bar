package util

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLimitBody(t *testing.T) {
	t.Parallel()
	resp := &http.Response{Body: io.NopCloser(strings.NewReader(strings.Repeat("a", MaxResponseSize+1)))}
	LimitBody(resp)
	b, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	assert.Len(t, b, MaxResponseSize)
	require.NoError(t, resp.Body.Close())
}

func TestCheckRedirect(t *testing.T) {
	t.Parallel()
	var got *http.Request
	target := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = r }))
	t.Cleanup(target.Close)
	// The test server listens on 127.0.0.1, so localhost is treated as another server
	other := strings.Replace(target.URL, "127.0.0.1", "localhost", 1)

	var location string
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, location, http.StatusTemporaryRedirect)
	}))
	t.Cleanup(source.Close)

	client := &http.Client{CheckRedirect: CheckRedirect}
	do := func(method, to string) error {
		got, location = nil, to
		req, err := http.NewRequestWithContext(t.Context(), method, source.URL, strings.NewReader("token"))
		require.NoError(t, err)
		req.Header.Set("Api-Secret", "secret")
		req.Header.Set("Authorization", "Bearer token")
		resp, err := client.Do(req)
		if err == nil {
			_ = resp.Body.Close()
		}
		return err
	}

	require.NoError(t, do(http.MethodGet, target.URL))
	assert.Equal(t, "secret", got.Header.Get("Api-Secret"))
	assert.Equal(t, "Bearer token", got.Header.Get("Authorization"))

	require.NoError(t, do(http.MethodGet, other))
	assert.Empty(t, got.Header.Get("Api-Secret"))
	assert.Empty(t, got.Header.Get("Authorization"))

	require.NoError(t, do(http.MethodPost, target.URL))
	assert.NotNil(t, got)

	require.ErrorIs(t, do(http.MethodPost, other), ErrUnsafeRedirect)
	assert.Nil(t, got)

	require.ErrorIs(t, do(http.MethodGet, source.URL), ErrTooManyRedirects)
}

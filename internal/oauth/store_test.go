package oauth

import (
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gabe565.com/nightscout-menu-bar/internal/config"
	"gabe565.com/nightscout-menu-bar/internal/secret"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/oauth2"
)

type fakeServer struct {
	*httptest.Server
	polls        atomic.Int32
	refreshToken atomic.Value
	revoked      atomic.Bool
}

func newFakeServer(t *testing.T) *fakeServer {
	t.Helper()
	f := &fakeServer{}
	f.refreshToken.Store("refresh-1")

	writeJSON := func(w http.ResponseWriter, status int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/oauth-authorization-server", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{
			"token_endpoint":                f.URL + "/api/oauth/token",
			"device_authorization_endpoint": "/api/oauth/device",
			"registration_endpoint":         "/api/oauth/register",
			"revocation_endpoint":           "/api/oauth/revoke",
		})
	})
	mux.HandleFunc("POST /api/oauth/register", func(w http.ResponseWriter, r *http.Request) {
		var req registrationRequest
		if !assert.NoError(t, json.NewDecoder(r.Body).Decode(&req)) {
			return
		}
		assert.Equal(t, SoftwareID, req.SoftwareID)
		assert.Equal(t, Scope, req.Scope)
		assert.NotNil(t, req.RedirectURIs)
		writeJSON(w, http.StatusCreated, map[string]string{"client_id": "client-1"})
	})
	mux.HandleFunc("POST /api/oauth/device", func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "client-1", r.FormValue("client_id"))
		assert.Equal(t, Scope, r.FormValue("scope"))
		writeJSON(w, http.StatusOK, map[string]any{
			"device_code":               "device-1",
			"user_code":                 "BCTV-3KMN",
			"verification_uri":          f.URL + "/oauth/device",
			"verification_uri_complete": f.URL + "/oauth/device?user_code=BCTV-3KMN",
			"expires_in":                1800,
			"interval":                  1,
		})
	})
	mux.HandleFunc("POST /api/oauth/token", func(w http.ResponseWriter, r *http.Request) {
		switch r.FormValue("grant_type") {
		case "urn:ietf:params:oauth:grant-type:device_code":
			assert.Equal(t, "device-1", r.FormValue("device_code"))
			if f.polls.Add(1) == 1 {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "authorization_pending"})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"access_token":  "access-1",
				"token_type":    "Bearer",
				"expires_in":    900,
				"refresh_token": "refresh-1",
				"scope":         Scope,
			})
		case "refresh_token":
			if r.FormValue("refresh_token") != f.refreshToken.Load() {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_grant"})
				return
			}
			f.refreshToken.Store("refresh-2")
			writeJSON(w, http.StatusOK, map[string]any{
				"access_token":  "access-2",
				"token_type":    "Bearer",
				"expires_in":    900,
				"refresh_token": "refresh-2",
			})
		default:
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unsupported_grant_type"})
		}
	})
	mux.HandleFunc("POST /api/oauth/revoke", func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, f.refreshToken.Load(), r.FormValue("token"))
		f.revoked.Store(true)
		w.WriteHeader(http.StatusOK)
	})

	f.Server = httptest.NewServer(mux)
	t.Cleanup(f.Close)
	return f
}

func newTestStore(t *testing.T) *Store {
	t.Helper()
	dir := t.TempDir()
	conf := config.New()
	conf.File = filepath.Join(dir, "config.toml")
	conf.Secrets = secret.NewWithBackend(dir, &secret.Memory{})
	return NewStore(conf)
}

func TestStore_Connect(t *testing.T) {
	t.Parallel()
	server := newFakeServer(t)
	store := newTestStore(t)

	var code *oauth2.DeviceAuthResponse
	require.NoError(t, store.Connect(t.Context(), server.URL+"/", func(auth *oauth2.DeviceAuthResponse) {
		code = auth
	}))
	require.NotNil(t, code)
	assert.Equal(t, "BCTV-3KMN", code.UserCode)
	assert.EqualValues(t, 2, server.polls.Load())

	assert.True(t, store.Connected(server.URL))
	assert.True(t, store.Connected(server.URL+"/"))
	assert.False(t, store.Connected("https://example.com"))

	token, err := store.Token(t.Context(), server.URL)
	require.NoError(t, err)
	assert.Equal(t, "access-1", token)

	_, err = store.Token(t.Context(), "https://example.com")
	require.ErrorIs(t, err, ErrNotConnected)

	// Credentials persist with restricted permissions
	p, err := store.path()
	require.NoError(t, err)
	stat, err := os.Stat(p)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), stat.Mode().Perm())

	// Tokens are kept in the secret store, not the file
	contents, err := os.ReadFile(p)
	require.NoError(t, err)
	assert.NotContains(t, string(contents), "access-1")
	assert.NotContains(t, string(contents), "refresh-1")

	reloaded := NewStore(store.config)
	require.NoError(t, reloaded.Load())
	assert.True(t, reloaded.Connected(server.URL))
	assert.Equal(t, server.URL+"/api/oauth/revoke", reloaded.creds.RevokeURL)
}

func TestStore_Token(t *testing.T) {
	t.Parallel()

	t.Run("not connected", func(t *testing.T) {
		t.Parallel()
		_, err := newTestStore(t).Token(t.Context(), "https://example.com")
		require.ErrorIs(t, err, ErrNotConnected)
	})

	t.Run("refreshes and rotates", func(t *testing.T) {
		t.Parallel()
		server := newFakeServer(t)
		store := newTestStore(t)
		require.NoError(t, store.saveLocked(&Credentials{
			URL:          server.URL,
			ClientID:     "client-1",
			TokenURL:     server.URL + "/api/oauth/token",
			AccessToken:  "access-1",
			RefreshToken: "refresh-1",
			Expiry:       time.Now().Add(30 * time.Second),
		}))

		token, err := store.Token(t.Context(), server.URL)
		require.NoError(t, err)
		assert.Equal(t, "access-2", token)

		reloaded := NewStore(store.config)
		require.NoError(t, reloaded.Load())
		assert.Equal(t, "refresh-2", reloaded.creds.RefreshToken)
		assert.Equal(t, "access-2", reloaded.creds.AccessToken)
	})

	t.Run("invalid grant clears credentials", func(t *testing.T) {
		t.Parallel()
		server := newFakeServer(t)
		store := newTestStore(t)
		require.NoError(t, store.saveLocked(&Credentials{
			URL:          server.URL,
			ClientID:     "client-1",
			TokenURL:     server.URL + "/api/oauth/token",
			RefreshToken: "revoked",
		}))

		_, err := store.Token(t.Context(), server.URL)
		require.ErrorIs(t, err, ErrExpired)
		assert.False(t, store.Connected(server.URL))

		p, err := store.path()
		require.NoError(t, err)
		assert.NoFileExists(t, p)
	})
}

func TestStore_Disconnect(t *testing.T) {
	t.Parallel()
	server := newFakeServer(t)
	store := newTestStore(t)
	require.NoError(t, store.saveLocked(&Credentials{
		URL:          server.URL,
		ClientID:     "client-1",
		RevokeURL:    server.URL + "/api/oauth/revoke",
		RefreshToken: "refresh-1",
	}))

	require.NoError(t, store.Disconnect(t.Context()))
	assert.True(t, server.revoked.Load())
	assert.False(t, store.Connected(server.URL))
}

func TestResolveEndpoint(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, base, endpoint, want string
	}{
		{"relative", "https://example.com", "/api/oauth/token", "https://example.com/api/oauth/token"},
		{"same host", "https://example.com", "https://example.com/token", "https://example.com/token"},
		{"upgraded to https", "http://example.com", "https://example.com/token", "https://example.com/token"},
		{"downgraded to http", "https://example.com", "http://example.com/token", "https://example.com/token"},
		{"other host", "https://example.com", "https://example.org/token", "https://example.com/token"},
		{"public domain", "http://192.168.1.2:1612", "https://example.com/token", "http://192.168.1.2:1612/token"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			base, err := url.Parse(tt.base)
			require.NoError(t, err)
			got, err := resolveEndpoint(base, tt.endpoint)
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestStore_LoadResolvesEndpoints(t *testing.T) {
	t.Parallel()
	store := newTestStore(t)
	require.NoError(t, store.saveLocked(&Credentials{
		URL:          "https://example.com",
		TokenURL:     "https://example.org/token",
		RevokeURL:    "https://example.org/revoke",
		RefreshToken: "refresh-1",
	}))

	reloaded := NewStore(store.config)
	require.NoError(t, reloaded.Load())
	assert.Equal(t, "https://example.com/token", reloaded.creds.TokenURL)
	assert.Equal(t, "https://example.com/revoke", reloaded.creds.RevokeURL)
}

func TestPollInterval(t *testing.T) {
	t.Parallel()
	assert.EqualValues(t, 5, pollInterval(0))
	assert.EqualValues(t, 5, pollInterval(-2))
	assert.EqualValues(t, 1, pollInterval(1))
	assert.EqualValues(t, 60, pollInterval(math.MaxInt64))
}

func TestStore_revokeLocked(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(server.Close)
	store := newTestStore(t)
	store.creds = &Credentials{URL: server.URL, RevokeURL: server.URL, RefreshToken: "refresh-1"}
	require.ErrorIs(t, store.revokeLocked(t.Context()), ErrRevocation)
}

func TestValidateApprovalURL(t *testing.T) {
	t.Parallel()
	for _, u := range []string{"https://example.com/oauth/device?user_code=A", "http://192.168.1.2:1612/oauth/device"} {
		require.NoError(t, validateApprovalURL(u), u)
	}
	for _, u := range []string{
		"", "/oauth/device", "file:///Applications/Calculator.app", "/Applications/Calculator.app",
		`\\\\example.com\share\app.exe`, "ssh://example.com", "javascript:alert(1)", "https:///path", "https:example.com",
	} {
		require.ErrorIs(t, validateApprovalURL(u), ErrApprovalURL, u)
	}
}

func TestStore_ConnectRejectsApprovalURL(t *testing.T) {
	t.Parallel()
	for _, field := range []string{"verification_uri", "verification_uri_complete"} {
		t.Run(field, func(t *testing.T) {
			t.Parallel()
			mux := http.NewServeMux()
			mux.HandleFunc("GET /.well-known/oauth-authorization-server", func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(`{"token_endpoint":"/token","device_authorization_endpoint":"/device",` +
					`"registration_endpoint":"/register"}`))
			})
			mux.HandleFunc("POST /register", func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(`{"client_id":"client-1"}`))
			})
			mux.HandleFunc("POST /device", func(w http.ResponseWriter, _ *http.Request) {
				res := map[string]any{"device_code": "device-1", "verification_uri": "https://example.com"}
				res[field] = "file:///Applications/Calculator.app"
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(res)
			})
			server := httptest.NewServer(mux)
			t.Cleanup(server.Close)

			err := newTestStore(t).Connect(t.Context(), server.URL, func(*oauth2.DeviceAuthResponse) {
				t.Error("approval URL was opened")
			})
			require.ErrorIs(t, err, ErrApprovalURL)
		})
	}
}

func TestDiscover_Unsupported(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(server.Close)

	_, err := Discover(t.Context(), server.Client(), server.URL)
	require.ErrorIs(t, err, ErrUnsupported)
}

func TestStore_Watch(t *testing.T) {
	t.Parallel()
	store := newTestStore(t)
	other := NewStore(store.config)

	changed := make(chan struct{}, 1)
	require.NoError(t, store.Watch(t.Context(), func() {
		changed <- struct{}{}
	}))

	// Another process connecting
	other.mu.Lock()
	require.NoError(t, other.saveLocked(&Credentials{URL: "https://example.com", RefreshToken: "refresh-1"}))
	other.mu.Unlock()
	select {
	case <-changed:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for connect")
	}
	assert.True(t, store.Connected("https://example.com"))

	// Another process disconnecting
	other.mu.Lock()
	require.NoError(t, other.clearLocked())
	other.mu.Unlock()
	select {
	case <-changed:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for disconnect")
	}
	assert.False(t, store.Connected("https://example.com"))
}

func TestStore_Supported(t *testing.T) {
	t.Parallel()
	store := newTestStore(t)
	assert.True(t, store.Supported(t.Context(), newFakeServer(t).URL))

	nightscout := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(nightscout.Close)
	assert.False(t, store.Supported(t.Context(), nightscout.URL))
}

// Nocturne answers polls that arrive before the interval has elapsed with slow_down,
// with no tolerance for network jitter.
func TestStore_ConnectPollsWithMargin(t *testing.T) {
	t.Parallel()
	var (
		mu       sync.Mutex
		lastPoll time.Time
		polls    int
		slowDown int
	)
	mux := http.NewServeMux()
	var server *httptest.Server
	writeJSON := func(w http.ResponseWriter, status int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	}
	mux.HandleFunc("GET /.well-known/oauth-authorization-server", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{
			"token_endpoint":                "/token",
			"device_authorization_endpoint": "/device",
			"registration_endpoint":         "/register",
		})
	})
	mux.HandleFunc("POST /register", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusCreated, map[string]string{"client_id": "client-1"})
	})
	mux.HandleFunc("POST /device", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"device_code": "device-1", "user_code": "CODE", "verification_uri": server.URL, "interval": 1,
		})
	})
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		now := time.Now()
		early := !lastPoll.IsZero() && now.Sub(lastPoll) < time.Second
		lastPoll = now
		if early {
			slowDown++
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "slow_down"})
			return
		}
		if polls++; polls < 3 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "authorization_pending"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"access_token": "access-1", "token_type": "Bearer", "expires_in": 900, "refresh_token": "refresh-1",
		})
	})
	server = httptest.NewServer(mux)
	t.Cleanup(server.Close)

	store := newTestStore(t)
	require.NoError(t, store.Connect(t.Context(), server.URL, func(*oauth2.DeviceAuthResponse) {}))
	mu.Lock()
	defer mu.Unlock()
	assert.Equal(t, 3, polls)
	assert.Zero(t, slowDown)
}

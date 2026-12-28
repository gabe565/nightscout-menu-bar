package oauth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"

	"gabe565.com/nightscout-menu-bar/internal/util"
	"golang.org/x/oauth2"
)

const (
	ClientName = "Nightscout Menu Bar"
	SoftwareID = "com.gabe565.nightscout-menu-bar"
	ClientURI  = "https://github.com/gabe565/nightscout-menu-bar"
	Scope      = "glucose.read"
)

var (
	ErrUnsupported  = errors.New("server does not support connected apps; is this a Nocturne server?")
	ErrRegistration = errors.New("client registration failed")
	ErrApprovalURL  = errors.New("server returned an invalid approval URL")
)

// Metadata is the subset of RFC 8414 authorization server metadata used by the device flow.
type Metadata struct {
	TokenEndpoint               string `json:"token_endpoint"`
	DeviceAuthorizationEndpoint string `json:"device_authorization_endpoint"`
	RegistrationEndpoint        string `json:"registration_endpoint"`
	RevocationEndpoint          string `json:"revocation_endpoint"`
}

func Discover(ctx context.Context, client *http.Client, baseURL string) (*Metadata, error) {
	base, err := url.Parse(baseURL)
	if err != nil {
		return nil, err
	}

	u := *base
	u.Path = path.Join(u.Path, ".well-known", "oauth-authorization-server")
	u.RawQuery = ""

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	util.LimitBody(resp)
	defer func() {
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
	}()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w (discovery returned %d)", ErrUnsupported, resp.StatusCode)
	}

	var meta Metadata
	if err := json.NewDecoder(resp.Body).Decode(&meta); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnsupported, err)
	}
	if meta.TokenEndpoint == "" || meta.DeviceAuthorizationEndpoint == "" || meta.RegistrationEndpoint == "" {
		return nil, fmt.Errorf("%w (device flow not advertised)", ErrUnsupported)
	}

	// Endpoints may be relative to the server
	for _, endpoint := range []*string{
		&meta.TokenEndpoint,
		&meta.DeviceAuthorizationEndpoint,
		&meta.RegistrationEndpoint,
		&meta.RevocationEndpoint,
	} {
		if *endpoint == "" {
			continue
		}
		if *endpoint, err = resolveEndpoint(base, *endpoint); err != nil {
			return nil, err
		}
	}

	return &meta, nil
}

// resolveEndpoint resolves an endpoint which may be relative to the server.
// Tokens are only ever sent to the configured server, so an endpoint on another host is
// requested from the configured one instead. This is common when connecting by IP address,
// since Nocturne always returns its public domain.
func resolveEndpoint(base *url.URL, endpoint string) (string, error) {
	ref, err := url.Parse(endpoint)
	if err != nil {
		return "", err
	}
	u := base.ResolveReference(ref)
	if !util.SameServer(base, u) {
		u.Scheme, u.Host, u.User = base.Scheme, base.Host, base.User
	}
	return u.String(), nil
}

type registrationRequest struct {
	ClientName      string   `json:"client_name"`
	ClientURI       string   `json:"client_uri"`
	RedirectURIs    []string `json:"redirect_uris"`
	Scope           string   `json:"scope"`
	SoftwareID      string   `json:"software_id"`
	SoftwareVersion string   `json:"software_version,omitempty"`
}

type registrationResponse struct {
	ClientID string `json:"client_id"`
}

// Register sends no redirect URIs since only the device flow is used.
func Register(ctx context.Context, client *http.Client, endpoint, version string) (string, error) {
	body, err := json.Marshal(registrationRequest{
		ClientName:      ClientName,
		ClientURI:       ClientURI,
		RedirectURIs:    []string{},
		Scope:           Scope,
		SoftwareID:      SoftwareID,
		SoftwareVersion: version,
	})
	if err != nil {
		return "", err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	util.LimitBody(resp)
	defer func() {
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
	}()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return "", fmt.Errorf("%w: %d %s", ErrRegistration, resp.StatusCode, bytes.TrimSpace(msg))
	}

	var reg registrationResponse
	if err := json.NewDecoder(resp.Body).Decode(&reg); err != nil {
		return "", err
	}
	if reg.ClientID == "" {
		return "", fmt.Errorf("%w: no client_id returned", ErrRegistration)
	}
	return reg.ClientID, nil
}

// validateApprovalURL only allows web pages, since the URL is passed to the
// system's opener, which can also open files and other apps.
func validateApprovalURL(s string) error {
	u, err := url.Parse(s)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrApprovalURL, err)
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("%w: %q", ErrApprovalURL, s)
	}
	return nil
}

func oauthConfig(clientID string, meta *Metadata) *oauth2.Config {
	return &oauth2.Config{
		ClientID: clientID,
		Scopes:   []string{Scope},
		Endpoint: oauth2.Endpoint{
			TokenURL:      meta.TokenEndpoint,
			DeviceAuthURL: meta.DeviceAuthorizationEndpoint,
			AuthStyle:     oauth2.AuthStyleInParams,
		},
	}
}

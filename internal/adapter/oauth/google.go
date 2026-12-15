package oauth

import (
	"app/config"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
)

var (
	SCOPES = []string{"profile", "email"}
)

const (
	googleUserInfoURL = "https://www.googleapis.com/oauth2/v2/userinfo"
	googleHTTPTimeout = 10 * time.Second
	maxUserInfoBytes  = 1 << 20
)

// GoogleUserInfo is the subset of the Google userinfo response the app uses.
type GoogleUserInfo struct {
	Email         string `json:"email"`
	Name          string `json:"name"`
	VerifiedEmail bool   `json:"verified_email"`
}

//go:generate mockgen -source=google.go -destination=mocks/google.go -package=mocks
type GoogleAdapter interface {
	AuthCodeURL(state string) string
	// GetUserInfo exchanges an authorization code and returns the user's Google profile.
	GetUserInfo(ctx context.Context, code string) (*GoogleUserInfo, error)
}

type GoogleAdapterImpl struct {
	Conf       *config.Config `inject:"config"`
	OAuth2     *oauth2.Config
	HTTPClient *http.Client
}

func (g *GoogleAdapterImpl) Startup() error {
	g.OAuth2 = &oauth2.Config{
		RedirectURL:  g.Conf.OAuth2.RedirectURL,
		ClientID:     g.Conf.OAuth2.GoogleClientID,
		ClientSecret: g.Conf.OAuth2.GoogleClientSecret,
		Scopes:       SCOPES,
		Endpoint:     google.Endpoint,
	}
	g.HTTPClient = &http.Client{Timeout: googleHTTPTimeout}

	return nil
}

func (g *GoogleAdapterImpl) Shutdown() error {
	return nil
}

func (g *GoogleAdapterImpl) AuthCodeURL(state string) string {
	return g.OAuth2.AuthCodeURL(state)
}

func (g *GoogleAdapterImpl) GetUserInfo(ctx context.Context, code string) (*GoogleUserInfo, error) {
	// Use our client (with timeout) for the token exchange and the userinfo call.
	ctx = context.WithValue(ctx, oauth2.HTTPClient, g.HTTPClient)

	tok, err := g.OAuth2.Exchange(ctx, code)
	if err != nil {
		return nil, fmt.Errorf("exchange code: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, googleUserInfoURL, nil)
	if err != nil {
		return nil, fmt.Errorf("build userinfo request: %w", err)
	}

	// The access token goes in the Authorization header (via the oauth2 client),
	// never in the URL where proxies and logs would record it.
	resp, err := g.OAuth2.Client(ctx, tok).Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch userinfo: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch userinfo: unexpected status %d", resp.StatusCode)
	}

	info := new(GoogleUserInfo)
	if errDecode := json.NewDecoder(io.LimitReader(resp.Body, maxUserInfoBytes)).Decode(info); errDecode != nil {
		return nil, fmt.Errorf("decode userinfo: %w", errDecode)
	}

	return info, nil
}

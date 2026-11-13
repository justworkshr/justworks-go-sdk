package justworks

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds one credential type and one company connection. App credentials
// remain separate from the token cache. Zero values select production defaults;
// environment configuration is read only by the explicit ConfigFromEnv/FromEnv helpers.
type Config struct {
	Environment, BaseURL, AuthorizeURL, TokenURL, RedirectURI string
	ClientID, ClientSecret, APIKey, AccessToken, RefreshToken string
	ExpiresAt                                                 time.Time

	// Scopes optionally requests a subset of the app's permissions. Nil or empty
	// omits the OAuth scope parameter, leaving defaults to the authorization server.
	Scopes                  []string
	ConnectionID, TokenFile string
	Headless                bool
}

func (Config) String() string     { return "justworks.Config{credentials:redacted}" }
func (c Config) GoString() string { return c.String() }

func normalizeConfig(c Config) (Config, error) {
	if c.Environment == "" {
		c.Environment = "production"
	}
	if c.Environment != "production" && c.Environment != "staging" {
		return c, &ConfigurationError{"Environment must be production or staging"}
	}
	if c.BaseURL == "" {
		c.BaseURL = "https://public-api.justworks.com"
		if c.Environment == "staging" {
			c.BaseURL = "https://partner-api-v1-gateway-staging.nonprod.vibe.justworks.com"
		}
	}
	c.BaseURL = strings.TrimRight(c.BaseURL, "/")
	if c.AuthorizeURL == "" {
		c.AuthorizeURL = "https://payroll.justworks.com/oauth/authorize"
		if c.Environment == "staging" {
			c.AuthorizeURL = "https://neon.dev.justworks.com/oauth/authorize"
		}
	}
	if c.TokenURL == "" {
		c.TokenURL = c.BaseURL + "/oauth/token"
	}
	if c.RedirectURI == "" {
		c.RedirectURI = "http://127.0.0.1:8765/callback"
	}
	if c.ConnectionID == "" {
		c.ConnectionID = "default"
	}
	c.Scopes = append([]string(nil), c.Scopes...)
	for _, scope := range c.Scopes {
		// RFC 6749 scope-token; reject accidental combined scopes or whitespace.
		if scope == "" {
			return c, &ConfigurationError{"Each scope must be a nonempty OAuth scope token"}
		}
		for _, r := range scope {
			if r < 0x21 || r > 0x7e || r == '"' || r == '\\' {
				return c, &ConfigurationError{"Each scope must be a single OAuth scope token"}
			}
		}
	}
	if c.ClientSecret != "" && c.ClientID == "" {
		return c, &ConfigurationError{"ClientSecret requires ClientID"}
	}
	if c.RefreshToken != "" && c.ClientID == "" {
		return c, &ConfigurationError{"A managed refresh token requires ClientID"}
	}
	for _, endpoint := range []string{c.BaseURL, c.AuthorizeURL, c.TokenURL} {
		if err := validateURL(endpoint); err != nil {
			return c, err
		}
		u, _ := url.Parse(endpoint)
		if c.Environment == "staging" && (u.Hostname() == "public-api.justworks.com" || u.Hostname() == "payroll.justworks.com") {
			return c, &ConfigurationError{"Staging must use staging endpoints"}
		}
	}
	if c.APIKey != "" && (c.ClientID != "" || c.ClientSecret != "" || c.AccessToken != "" || c.RefreshToken != "") {
		return c, &ConfigurationError{"Choose one credential type: API key or OAuth"}
	}
	if c.APIKey != "" {
		for _, s := range c.Scopes {
			if strings.HasSuffix(s, ":write") {
				return c, &ConfigurationError{"Write scopes require an OAuth app instead of an API key"}
			}
		}
	}
	for _, token := range []string{c.APIKey, c.AccessToken, c.RefreshToken} {
		if token != "" && !validToken(token) {
			return c, &ConfigurationError{"Credential contains invalid characters"}
		}
	}
	return c, nil
}
func validateURL(raw string) error {
	u, e := url.Parse(raw)
	if e != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost" || u.Hostname() == "::1"))) {
		return &ConfigurationError{"Endpoints require HTTPS; HTTP is permitted only on loopback"}
	}
	return nil
}
func (c Config) binding() string {
	b, _ := json.Marshal([]string{c.Environment, c.BaseURL, c.AuthorizeURL, c.TokenURL, c.ClientID, c.ConnectionID})
	return fmt.Sprintf("%x", sha256.Sum256(b))
}
func validToken(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < 33 || r > 126 {
			return false
		}
	}
	return true
}

// ConfigFromEnv reads JUSTWORKS_* variables only. It never imports another SDK's
// files or credentials and never merges production and staging config files.
func ConfigFromEnv() (Config, error) {
	c := Config{Environment: os.Getenv("JUSTWORKS_ENVIRONMENT"), BaseURL: os.Getenv("JUSTWORKS_BASE_URL"), AuthorizeURL: os.Getenv("JUSTWORKS_AUTHORIZE_URL"), TokenURL: os.Getenv("JUSTWORKS_TOKEN_URL"), RedirectURI: os.Getenv("JUSTWORKS_REDIRECT_URI"), ClientID: os.Getenv("JUSTWORKS_CLIENT_ID"), ClientSecret: os.Getenv("JUSTWORKS_CLIENT_SECRET"), APIKey: os.Getenv("JUSTWORKS_API_KEY"), AccessToken: os.Getenv("JUSTWORKS_ACCESS_TOKEN"), RefreshToken: os.Getenv("JUSTWORKS_REFRESH_TOKEN"), ConnectionID: os.Getenv("JUSTWORKS_CONNECTION_ID"), TokenFile: os.Getenv("JUSTWORKS_TOKEN_FILE")}
	if s, ok := os.LookupEnv("JUSTWORKS_SCOPES"); ok {
		c.Scopes = strings.Fields(s)
	}
	if s := os.Getenv("JUSTWORKS_INTERACTIVE"); s != "" {
		interactive, e := strconv.ParseBool(s)
		if e != nil {
			return c, &ConfigurationError{"JUSTWORKS_INTERACTIVE must be true or false"}
		}
		c.Headless = !interactive
	}
	if s := os.Getenv("JUSTWORKS_EXPIRES_AT"); s != "" {
		t, e := time.Parse(time.RFC3339, s)
		if e != nil {
			return c, &ConfigurationError{"JUSTWORKS_EXPIRES_AT must be an RFC3339 timestamp"}
		}
		c.ExpiresAt = t
	}
	return normalizeConfig(c)
}

// Ptr makes optional request fields convenient without losing absent/null semantics.
func Ptr[T any](v T) *T { return &v }

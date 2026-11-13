package justworks

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
)

// Diagnostics proves only unauthenticated server metadata and contract identity.
// It does not establish app credentials, consent, API key availability or scopes.
type Diagnostics struct {
	Environment, APIVersion, SpecSHA256 string
	OAuthMetadataVerified               bool
}

func (c *Client) Doctor(ctx context.Context) (Diagnostics, error) {
	result := Diagnostics{Environment: c.config.Environment, APIVersion: APIVersion, SpecSHA256: SpecSHA256}
	get := func(path string) ([]byte, error) {
		req, e := http.NewRequestWithContext(ctx, "GET", c.config.BaseURL+path, nil)
		if e != nil {
			return nil, &ConfigurationError{"Invalid diagnostics endpoint"}
		}
		req.Header.Set("User-Agent", "justworks-go-sdk/"+Version)
		res, e := c.http.Do(req)
		if e != nil {
			return nil, &TransportError{e}
		}
		defer res.Body.Close()
		raw, e := io.ReadAll(io.LimitReader(res.Body, c.maxResponseBytes+1))
		if e != nil {
			return nil, &TransportError{e}
		}
		if res.StatusCode != 200 || int64(len(raw)) > c.maxResponseBytes {
			return nil, &ResponseError{"Cannot verify public metadata/spec"}
		}
		return raw, nil
	}
	raw, e := get("/.well-known/oauth-authorization-server")
	if e != nil {
		return result, e
	}
	var metadata struct {
		Issuer    string   `json:"issuer"`
		Authorize string   `json:"authorization_endpoint"`
		Token     string   `json:"token_endpoint"`
		PKCE      []string `json:"code_challenge_methods_supported"`
		Methods   []string `json:"token_endpoint_auth_methods_supported"`
	}
	if json.Unmarshal(raw, &metadata) != nil || metadata.Issuer != c.config.BaseURL || metadata.Authorize != c.config.AuthorizeURL || metadata.Token != c.config.TokenURL || !slices.Contains(metadata.PKCE, "S256") || (c.config.ClientSecret != "" && !slices.Contains(metadata.Methods, "client_secret_post")) {
		return result, &ConfigurationError{"Configured OAuth endpoints/PKCE/auth method differ from server metadata"}
	}
	raw, e = get("/v1/docs?format=yaml")
	if e != nil {
		return result, e
	}
	if fmt.Sprintf("%x", sha256.Sum256(raw)) != SpecSHA256 {
		return result, &ResponseError{"Published OpenAPI differs from the SDK's pinned contract; review before upgrading"}
	}
	result.OAuthMetadataVerified = true
	return result, nil
}

package mcpserver

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/oauthex"

	gauth "github.com/wet-hands/libretroopers-server/internal/auth"
	"github.com/wet-hands/libretroopers-server/internal/roles"
)

// An assistant can connect by having the player sign in
// through it, as the MCP authorization spec describes, instead of being
// given a token:
//
//  1. Its first request to /mcp gets 401, with a WWW-Authenticate header
//     pointing at the protected resource metadata (RFC 9728), which names
//     the galaxy as the authorization server.
//  2. It reads the authorization server metadata (RFC 8414) and
//     registers itself at /oauth/register (RFC 7591).
//  3. It opens /oauth/authorize, a page of the web UI, where the player
//     signs in, chooses the areas it may use and approves it (see the
//     api package's ApproveAIConnect). Scopes name the areas, such as
//     "news:read"; an assistant that asks for none, or for ones the
//     player's roles don't allow, is offered reading what they do.
//  4. It swaps the code it gets back for tokens at /oauth/token, with
//     PKCE, and renews them there with its refresh token.
//
// Everything is relative to the galaxy's public URL, which assistants
// check against the address they were given.

// OAuth paths. The authorize page is the web UI's, not served here.
const (
	resourceMetadataPath   = "/.well-known/oauth-protected-resource"
	authServerMetadataPath = "/.well-known/oauth-authorization-server"
	authorizePath          = "/oauth/authorize"
	tokenPath              = "/oauth/token"
	registerPath           = "/oauth/register"
)

func (s *server) mountOAuth(mux *http.ServeMux) {
	mux.Handle(resourceMetadataPath, cors(get(s.resourceMetadata)))
	mux.Handle(resourceMetadataPath+Path, cors(get(s.resourceMetadata)))
	mux.Handle(authServerMetadataPath, cors(get(s.authServerMetadata)))
	mux.Handle(registerPath, cors(post(s.register)))
	mux.Handle(tokenPath, cors(post(s.token)))
}

// cors lets assistants that run in a browser use these endpoints. None
// of them reads cookies, so any origin may.
func cors(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Expose-Headers", "WWW-Authenticate, Mcp-Session-Id, Mcp-Protocol-Version")
		if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Mcp-Session-Id, Mcp-Protocol-Version, Last-Event-ID")
			w.Header().Set("Access-Control-Max-Age", "86400")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		h.ServeHTTP(w, r)
	})
}

func only(method string, h http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != method && (method != http.MethodGet || r.Method != http.MethodHead) {
			w.Header().Set("Allow", method)
			oauthError(w, http.StatusMethodNotAllowed, "invalid_request", "use "+method)
			return
		}
		h(w, r)
	})
}

func get(h http.HandlerFunc) http.Handler  { return only(http.MethodGet, h) }
func post(h http.HandlerFunc) http.Handler { return only(http.MethodPost, h) }

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// oauthError answers as OAuth endpoints do (RFC 6749, section 5.2).
func oauthError(w http.ResponseWriter, status int, code, description string) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, status, map[string]string{"error": code, "error_description": description})
}

// oauthCodes are the error codes OAuth clients know; others are sent as
// invalid_request, or temporarily_unavailable when the client should
// try again later.
var oauthCodes = []string{
	"invalid_request", "invalid_client", "invalid_grant", "unauthorized_client",
	"unsupported_grant_type", "invalid_scope", "invalid_target",
	"invalid_redirect_uri", "invalid_client_metadata",
}

func (s *server) fail(w http.ResponseWriter, err error) {
	var ae *gauth.Error
	if !errors.As(err, &ae) {
		s.log.Error("OAuth request failed", "err", err)
		oauthError(w, http.StatusInternalServerError, "server_error", "internal server error; the server logged it")
		return
	}
	code, status := ae.Code, ae.Status
	switch {
	case slices.Contains(oauthCodes, code):
	case status == http.StatusTooManyRequests || status == http.StatusServiceUnavailable:
		code = "temporarily_unavailable"
	default:
		code, status = "invalid_request", http.StatusBadRequest
	}
	if ae.RetryAfter > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(ae.RetryAfter.Seconds()+0.5)))
	}
	oauthError(w, status, code, ae.Message)
}

func (s *server) resourceMetadata(w http.ResponseWriter, _ *http.Request) {
	name := ""
	if s.deps.Settings != nil {
		name = s.deps.Settings.Config().Galaxy.Name
	}
	writeJSON(w, http.StatusOK, oauthex.ProtectedResourceMetadata{
		Resource:               s.deps.Auth.AIResource(),
		AuthorizationServers:   []string{s.deps.Auth.AIIssuer()},
		ScopesSupported:        roles.AllAIScopes(),
		BearerMethodsSupported: []string{"header"},
		ResourceName:           name,
	})
}

// authServerMeta is RFC 8414 metadata, with only the fields the galaxy
// has: oauthex.AuthServerMeta would send an empty jwks_uri.
type authServerMeta struct {
	Issuer                            string   `json:"issuer"`
	AuthorizationEndpoint             string   `json:"authorization_endpoint"`
	TokenEndpoint                     string   `json:"token_endpoint"`
	RegistrationEndpoint              string   `json:"registration_endpoint"`
	ScopesSupported                   []string `json:"scopes_supported"`
	ResponseTypesSupported            []string `json:"response_types_supported"`
	ResponseModesSupported            []string `json:"response_modes_supported"`
	GrantTypesSupported               []string `json:"grant_types_supported"`
	TokenEndpointAuthMethodsSupported []string `json:"token_endpoint_auth_methods_supported"`
	CodeChallengeMethodsSupported     []string `json:"code_challenge_methods_supported"`
	IssParameterSupported             bool     `json:"authorization_response_iss_parameter_supported"`
}

var grantTypes = []string{"authorization_code", "refresh_token"}

func (s *server) authServerMetadata(w http.ResponseWriter, _ *http.Request) {
	iss := s.deps.Auth.AIIssuer()
	writeJSON(w, http.StatusOK, authServerMeta{
		Issuer:                            iss,
		AuthorizationEndpoint:             iss + authorizePath,
		TokenEndpoint:                     iss + tokenPath,
		RegistrationEndpoint:              iss + registerPath,
		ScopesSupported:                   roles.AllAIScopes(),
		ResponseTypesSupported:            []string{"code"},
		ResponseModesSupported:            []string{"query"},
		GrantTypesSupported:               grantTypes,
		TokenEndpointAuthMethodsSupported: []string{"none"},
		CodeChallengeMethodsSupported:     []string{"S256"},
		IssParameterSupported:             true,
	})
}

// register is dynamic client registration (RFC 7591). Every assistant is
// a public client, which proves itself with PKCE rather than a secret,
// whatever it asks for.
func (s *server) register(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ClientName   string   `json:"client_name"`
		RedirectURIs []string `json:"redirect_uris"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		oauthError(w, http.StatusBadRequest, "invalid_client_metadata", "the body must be JSON client metadata")
		return
	}
	c, err := s.deps.Auth.RegisterAIClient(r.Context(), s.deps.ClientIP(r), req.ClientName, req.RedirectURIs)
	if err != nil {
		s.fail(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, map[string]any{
		"client_id":                  c.ID,
		"client_id_issued_at":        c.CreatedAt.Unix(),
		"client_name":                c.Name,
		"redirect_uris":              c.RedirectURIs,
		"grant_types":                grantTypes,
		"response_types":             []string{"code"},
		"token_endpoint_auth_method": "none",
		"scope":                      strings.Join(roles.AllAIScopes(), " "),
	})
}

// token swaps a code or a refresh token for tokens.
func (s *server) token(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		oauthError(w, http.StatusBadRequest, "invalid_request", "the body must be a form")
		return
	}
	f := r.PostForm
	clientID := f.Get("client_id")
	if id, _, ok := r.BasicAuth(); ok && clientID == "" {
		clientID = id // a client that sends an (unneeded) secret the basic way
	}
	if clientID == "" {
		oauthError(w, http.StatusBadRequest, "invalid_request", "client_id is required")
		return
	}
	var (
		g   gauth.AIGrant
		err error
	)
	switch f.Get("grant_type") {
	case "authorization_code":
		g, err = s.deps.Auth.ExchangeAICode(r.Context(), clientID, f.Get("code"), f.Get("redirect_uri"), f.Get("code_verifier"), f.Get("resource"))
	case "refresh_token":
		g, err = s.deps.Auth.RefreshAIToken(r.Context(), clientID, f.Get("refresh_token"), f.Get("resource"))
	default:
		oauthError(w, http.StatusBadRequest, "unsupported_grant_type", "use authorization_code or refresh_token")
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{
		"access_token":  g.AccessToken,
		"token_type":    "Bearer",
		"expires_in":    int(g.ExpiresIn / time.Second),
		"refresh_token": g.RefreshToken,
		"scope":         g.Scope,
	})
}

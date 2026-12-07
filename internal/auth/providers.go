package auth

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"

	"github.com/wet-hands/libretroopers-server/internal/admin"
	"github.com/wet-hands/libretroopers-server/internal/store/db"
)

// Kinds of sign-in provider.
const (
	// ProviderOIDC is an OpenID Connect provider, found from its issuer.
	ProviderOIDC = "oidc"
	// ProviderOAuth2 is a plain OAuth2 provider with a user-info address,
	// such as Discord or GitHub.
	ProviderOAuth2 = "oauth2"
)

// CallbackPath is where every provider sends the browser back.
const CallbackPath = "/api/v1/auth/oidc/callback"

// Provider is a sign-in provider a GM set up.
type Provider struct {
	ID       string
	Kind     string
	Name     string
	Enabled  bool
	Position int
	ProviderConfig
	UpdatedBy string
	UpdatedAt time.Time
}

// ProviderConfig is what talking to a provider needs, stored as JSON.
type ProviderConfig struct {
	ClientID     string   `json:"client_id"`
	ClientSecret string   `json:"client_secret,omitempty"`
	Scopes       []string `json:"scopes"`
	// Issuer is the OpenID Connect issuer (oidc only).
	Issuer string `json:"issuer,omitempty"`
	// The rest is for oauth2 only.
	AuthURL     string `json:"auth_url,omitempty"`
	TokenURL    string `json:"token_url,omitempty"`
	UserinfoURL string `json:"userinfo_url,omitempty"`
	// IDField is the user-info field holding the account's stable ID.
	IDField string `json:"id_field,omitempty"`
	// NameField lists user-info fields to take a name from,
	// comma-separated; the first non-empty one wins.
	NameField string `json:"name_field,omitempty"`
}

// IdentityIssuer is what identities from the provider are stored under:
// the OpenID issuer, or for OAuth2 the user-info address. Renaming a
// provider's ID keeps its players' identities working.
func (p Provider) IdentityIssuer() string {
	if p.Kind == ProviderOAuth2 {
		return p.UserinfoURL
	}
	return p.Issuer
}

func providerFromRow(r db.AuthProvider) (Provider, error) {
	p := Provider{ID: r.ID, Kind: r.Kind, Name: r.Name, Enabled: r.Enabled, Position: int(r.Position), UpdatedBy: r.UpdatedBy, UpdatedAt: r.UpdatedAt}
	if err := json.Unmarshal([]byte(r.Config), &p.ProviderConfig); err != nil {
		return Provider{}, err
	}
	return p, nil
}

// ListProviders returns every sign-in provider, in sign-in page order.
func (s *Service) ListProviders(ctx context.Context) ([]Provider, error) {
	rows, err := s.store.ListProviders(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Provider, 0, len(rows))
	for _, r := range rows {
		p, err := providerFromRow(r)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

// EnabledProviders returns the providers players can sign in with.
func (s *Service) EnabledProviders(ctx context.Context) ([]Provider, error) {
	all, err := s.ListProviders(ctx)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(all, func(p Provider) bool { return !p.Enabled }), nil
}

// ProviderAccounts counts the accounts linked to each provider.
func (s *Service) ProviderAccounts(ctx context.Context) (map[string]int64, error) {
	rows, err := s.store.CountProviderIdentities(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]int64{}
	for _, r := range rows {
		out[r.Provider] = r.N
	}
	return out, nil
}

// enabledProvider returns a provider players can use now.
func (s *Service) enabledProvider(ctx context.Context, id string) (Provider, error) {
	r, err := s.store.GetProvider(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return Provider{}, fail(http.StatusNotFound, "not_found", "no sign-in provider %q", id)
	}
	if err != nil {
		return Provider{}, err
	}
	p, err := providerFromRow(r)
	if err != nil {
		return Provider{}, err
	}
	if !p.Enabled {
		return Provider{}, fail(http.StatusNotFound, "not_found", "sign-in with %s is turned off", p.Name)
	}
	return p, nil
}

var providerIDRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

// SaveProvider adds or changes a provider. With keepSecret, the stored
// client secret stays.
func (s *Service) SaveProvider(ctx context.Context, actor string, p Provider, keepSecret bool) (Provider, error) {
	bad := func(format string, args ...any) (Provider, error) {
		return Provider{}, fail(http.StatusBadRequest, "invalid_provider", format, args...)
	}
	p.Name = strings.TrimSpace(p.Name)
	p.ClientID = strings.TrimSpace(p.ClientID)
	p.Issuer = strings.TrimRight(strings.TrimSpace(p.Issuer), "/")
	switch {
	case !providerIDRE.MatchString(p.ID):
		return bad("an ID is 1 to 32 characters of a-z, 0-9 and -, starting with a letter or digit")
	case p.Name == "" || len([]rune(p.Name)) > 64:
		return bad("a name is 1 to 64 characters")
	case p.ClientID == "":
		return bad("client_id is required")
	}
	scopes := []string{}
	for _, sc := range p.Scopes {
		for _, f := range strings.Fields(sc) {
			if !slices.Contains(scopes, f) {
				scopes = append(scopes, f)
			}
		}
	}
	p.Scopes = scopes
	switch p.Kind {
	case ProviderOIDC:
		if err := checkURL(p.Issuer); err != nil {
			return bad("issuer: %v", err)
		}
		if !slices.Contains(p.Scopes, oidc.ScopeOpenID) {
			p.Scopes = append([]string{oidc.ScopeOpenID}, p.Scopes...)
		}
		p.AuthURL, p.TokenURL, p.UserinfoURL, p.IDField, p.NameField = "", "", "", "", ""
	case ProviderOAuth2:
		for name, u := range map[string]string{"auth_url": p.AuthURL, "token_url": p.TokenURL, "userinfo_url": p.UserinfoURL} {
			if err := checkURL(u); err != nil {
				return bad("%s: %v", name, err)
			}
		}
		p.IDField = strings.TrimSpace(p.IDField)
		if p.IDField == "" {
			p.IDField = "id"
		}
		p.NameField = strings.TrimSpace(p.NameField)
		p.Issuer = ""
	default:
		return bad("kind must be oidc or oauth2")
	}

	if keepSecret {
		if old, err := s.store.GetProvider(ctx, p.ID); err == nil {
			if prev, err := providerFromRow(old); err == nil {
				p.ClientSecret = prev.ClientSecret
			}
		}
	}
	if p.Kind == ProviderOIDC && p.Enabled {
		if _, err := s.discover(ctx, p.Issuer); err != nil {
			return Provider{}, fail(http.StatusUnprocessableEntity, "provider_unreachable", "couldn't read the issuer's OpenID configuration: %v", err)
		}
	}

	raw, err := json.Marshal(p.ProviderConfig)
	if err != nil {
		return Provider{}, err
	}
	p.UpdatedBy, p.UpdatedAt = actor, s.now()
	err = s.store.InTx(ctx, func(q *db.Queries) error {
		if err := q.UpsertProvider(ctx, db.UpsertProviderParams{
			ID: p.ID, Kind: p.Kind, Name: p.Name, Enabled: p.Enabled, Position: int64(p.Position),
			Config: string(raw), UpdatedBy: actor, UpdatedAt: p.UpdatedAt,
		}); err != nil {
			return err
		}
		return admin.Audit(ctx, q, actor, "provider.save", map[string]any{"provider": p.ID, "kind": p.Kind, "name": p.Name, "enabled": p.Enabled})
	})
	return p, err
}

// DeleteProvider removes a provider. Identities from it stay, so adding
// it again restores them.
func (s *Service) DeleteProvider(ctx context.Context, actor, id string) error {
	return s.store.InTx(ctx, func(q *db.Queries) error {
		n, err := q.DeleteProvider(ctx, id)
		if err != nil {
			return err
		}
		if n == 0 {
			return fail(http.StatusNotFound, "not_found", "no sign-in provider %q", id)
		}
		return admin.Audit(ctx, q, actor, "provider.delete", map[string]any{"provider": id})
	})
}

// checkURL accepts https addresses, and http ones on this computer for
// testing.
func checkURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return errors.New("want a full https:// address")
	}
	if u.Scheme == "https" {
		return nil
	}
	if u.Scheme == "http" {
		host := u.Hostname()
		if ip := net.ParseIP(host); host == "localhost" || (ip != nil && ip.IsLoopback()) {
			return nil
		}
	}
	return errors.New("want an https:// address")
}

// discovery caches OpenID providers, which hold the issuer's endpoints
// and signing keys.
type discovery struct {
	mu sync.Mutex
	m  map[string]discovered
}

type discovered struct {
	p       *oidc.Provider
	fetched time.Time
}

// DiscoveryTTL is how long an issuer's OpenID configuration is reused.
const DiscoveryTTL = time.Hour

// discover returns the OpenID provider for issuer, fetching its
// configuration at most once an hour.
func (s *Service) discover(ctx context.Context, issuer string) (*oidc.Provider, error) {
	s.oidc.mu.Lock()
	d, ok := s.oidc.m[issuer]
	s.oidc.mu.Unlock()
	if ok && s.now().Sub(d.fetched) < DiscoveryTTL {
		return d.p, nil
	}
	// The provider keeps this context to fetch signing keys later, so it
	// must outlive the request.
	pctx := oidc.ClientContext(context.WithoutCancel(ctx), s.http)
	p, err := oidc.NewProvider(pctx, issuer)
	if err != nil {
		return nil, err
	}
	s.oidc.mu.Lock()
	s.oidc.m[issuer] = discovered{p: p, fetched: s.now()}
	s.oidc.mu.Unlock()
	return p, nil
}

package cloud

import (
	"context"
	"net/url"
	"strconv"
	"time"
)

// Sign-in makes visitors identify themselves before they reach a Docker
// service's public HTTP port or a static site. They use either your own OpenID
// Connect provider or, in members mode, their Simplifyd account.
//
// Changing sign-in needs a user session of an owner or developer: project
// tokens (sk_proj_*) can read settings and activity, and are refused changes.

// SignInMode is who visitors sign in with.
type SignInMode string

const (
	// SignInModeOIDC is your own identity provider, and the default.
	SignInModeOIDC SignInMode = "oidc"
	// SignInModeMembers admits members of the workspace, with their Simplifyd
	// account. The provider, access-rule and scope fields must be left empty.
	SignInModeMembers SignInMode = "members"
)

// SignInProtection is whether sign-in is in force.
type SignInProtection string

const (
	SignInOff SignInProtection = "off"
	// SignInPending: the change is still being applied, or couldn't be
	// confirmed.
	SignInPending SignInProtection = "pending"
	SignInActive  SignInProtection = "active"
)

// Outcomes of a sign-in event.
const (
	SignInOutcomeSignedIn      = "signed_in"
	SignInOutcomeRefused       = "refused"
	SignInOutcomeProviderError = "provider_error"
	SignInOutcomeSignedOut     = "signed_out"
	SignInOutcomeTokenAccepted = "token_accepted"
	SignInOutcomeTokenRefused  = "token_refused"
)

// SignInSettings is a sign-in configuration.
type SignInSettings struct {
	// Mode is SignInModeOIDC when empty.
	Mode SignInMode `json:"mode,omitempty"`
	// AllowedRoles limits members mode to these workspace roles: "owner",
	// "developer" or "billing". Empty admits every member.
	AllowedRoles []string `json:"allowed_roles,omitempty"`
	// IssuerURL is the provider's public HTTPS issuer URL.
	IssuerURL string `json:"issuer_url,omitempty"`
	ClientID  string `json:"client_id,omitempty"`
	// Scopes is openid, email and profile when empty.
	Scopes []string `json:"scopes,omitempty"`
	// AllowedEmails, AllowedEmailDomains, AllowedGroups and AllowedSubjects
	// say who may visit. AllowAnyUser admits anyone the provider signs in.
	AllowedEmails       []string `json:"allowed_emails,omitempty"`
	AllowedEmailDomains []string `json:"allowed_email_domains,omitempty"`
	AllowedGroups       []string `json:"allowed_groups,omitempty"`
	AllowedSubjects     []string `json:"allowed_subjects,omitempty"`
	AllowAnyUser        bool     `json:"allow_any_user,omitempty"`
	// TokenAudiences are audiences accepted in provider tokens sent by
	// scripts, besides ClientID.
	TokenAudiences []string `json:"token_audiences,omitempty"`
	// AllowPreflight forwards CORS preflight requests without sign-in.
	AllowPreflight bool `json:"allow_preflight,omitempty"`
	// AuthParams are extra parameters for the provider's authorization URL.
	AuthParams map[string]string `json:"auth_params,omitempty"`
	// PublicPaths skip sign-in, along with everything under them.
	PublicPaths []string `json:"public_paths,omitempty"`
	// SessionSeconds is how long a session lasts, from 300 to 604800; 16
	// hours when zero.
	SessionSeconds int32 `json:"session_seconds,omitempty"`
}

// UpdateSignInInput saves a sign-in configuration and turns it on.
type UpdateSignInInput struct {
	SignInSettings
	// ClientSecret is write-only. Leave it empty to keep the stored one,
	// which works while IssuerURL and ClientID are unchanged.
	ClientSecret string `json:"client_secret,omitempty"`
}

// SignIn is a sign-in configuration as the API reports it.
type SignIn struct {
	SignInSettings
	Enabled bool `json:"enabled"`
	// Available is whether sign-in can be set up here, and MembersAvailable
	// whether members mode can.
	Available        bool             `json:"available"`
	MembersAvailable bool             `json:"members_available"`
	ProtectionStatus SignInProtection `json:"protection_status"`
	// HasGatewayRoute is whether an HTTP gateway in the environment also
	// routes to the port.
	HasGatewayRoute bool `json:"has_gateway_route"`
	// Audience is what to verify in the signed identity the service receives.
	Audience string `json:"audience"`
	// RedirectURIs are the callback URIs to register with your provider.
	RedirectURIs []string `json:"redirect_uris"`
}

// SignInEvent is one entry of a sign-in's activity.
type SignInEvent struct {
	ID         int64     `json:"id"`
	OccurredAt time.Time `json:"occurred_at"`
	// Outcome is one of the SignInOutcome values.
	Outcome   string `json:"outcome"`
	Reason    string `json:"reason"`
	Hostname  string `json:"hostname"`
	Email     string `json:"email"`
	Subject   string `json:"subject"`
	ClientIP  string `json:"client_ip"`
	UserAgent string `json:"user_agent"`
}

// SignInEventPage is one page of sign-in activity, newest first.
type SignInEventPage struct {
	Events []SignInEvent `json:"events"`
	// NextCursor fetches the next page, with the same filters. Empty on the
	// last one.
	NextCursor string `json:"next_cursor"`
}

// SignInEventQuery filters sign-in activity. Events are kept for 30 days.
type SignInEventQuery struct {
	Email   string
	Subject string
	// Outcome is one of the SignInOutcome values.
	Outcome string
	// Limit is the page size, from 1 to 100; 50 when zero.
	Limit  int
	Cursor string
}

// SignInClient manages sign-in on one public HTTP port or static site. Obtain
// one via Services().SignIn(svcSlug, ingressPortSlug) or
// Services().StaticSite(svcSlug).SignIn().
type SignInClient struct {
	client *Client
	path   string
}

// SignIn returns a client for sign-in on one of a service's public HTTP ports.
// ingressPortSlug is the port's IngressPort.Slug, not its hostname.
func (s *ServicesClient) SignIn(svcSlug, ingressPortSlug string) *SignInClient {
	return &SignInClient{client: s.client, path: s.svcPath(svcSlug) + "/ingress/" + url.PathEscape(ingressPortSlug) + "/sign-in"}
}

// SignIn returns a client for sign-in on the site. It covers the site's
// domains and release previews.
func (c *StaticSitesClient) SignIn() *SignInClient {
	return &SignInClient{client: c.services.client, path: c.base() + "/sign-in"}
}

// Get returns the sign-in configuration.
func (c *SignInClient) Get(ctx context.Context) (*SignIn, error) {
	var out SignIn
	if err := c.client.get(ctx, c.path, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Update replaces the sign-in configuration and turns it on. Include every
// setting to keep: one left out goes back to its default. It takes effect
// without a deploy; ProtectionStatus turns active once it has.
func (c *SignInClient) Update(ctx context.Context, in UpdateSignInInput) (*SignIn, error) {
	var out SignIn
	if err := c.client.put(ctx, c.path, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Disable removes the sign-in configuration and ends its sessions. The port or
// site becomes open to everyone.
func (c *SignInClient) Disable(ctx context.Context) error {
	return c.client.delete(ctx, c.path, nil)
}

// SignOutAll ends every visitor's session. Tokens your provider issued work
// until they expire.
func (c *SignInClient) SignOutAll(ctx context.Context) error {
	return c.client.post(ctx, c.path+"/sign-out-all", nil, nil)
}

// TestConnection checks that a provider's configuration can be found at
// issuerURL, without saving anything. It doesn't check the client's
// credentials.
func (c *SignInClient) TestConnection(ctx context.Context, issuerURL string) error {
	return c.client.post(ctx, c.path+"/test-connection", map[string]string{"issuer_url": issuerURL}, nil)
}

// Events returns a page of sign-in activity, newest first.
func (c *SignInClient) Events(ctx context.Context, q SignInEventQuery) (*SignInEventPage, error) {
	v := url.Values{}
	for name, value := range map[string]string{"email": q.Email, "subject": q.Subject, "outcome": q.Outcome, "cursor": q.Cursor} {
		if value != "" {
			v.Set(name, value)
		}
	}
	if q.Limit > 0 {
		v.Set("limit", strconv.Itoa(q.Limit))
	}
	var out SignInEventPage
	if err := c.client.get(ctx, withQuery(c.path+"/events", v), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

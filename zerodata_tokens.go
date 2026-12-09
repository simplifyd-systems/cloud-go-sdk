package cloud

import (
	"context"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"time"
)

// #Zerodata tokens tell an HTTP gateway which of your users each request is
// from. Your backend signs a short-lived token for each signed-in user with one
// of the workspace's signing keys (ZeroDataTokenSigner does it in Go), and your
// app sends it on every request to the gateway. A route whose ZeroDataToken is
// optional or required then counts each user's data (ServicesClient.ZeroDataUsers),
// and a required route refuses zero-rated requests without a valid token.
const (
	// ZeroDataTokenHeader carries the token. A "Bearer " prefix is allowed.
	ZeroDataTokenHeader = "X-ZeroData-Token"
	// ZeroDataTokenCookie carries the token where a header can't be set, such
	// as page loads, images, video and websockets.
	ZeroDataTokenCookie = "zd_token"
	// MaxZeroDataTokenLifetime is the longest a token may be valid for, from
	// its iat to its exp.
	MaxZeroDataTokenLifetime = 24 * time.Hour
	// MaxZeroDataUserRef is the longest sub the edge accepts, in bytes.
	MaxZeroDataUserRef = 128
	// MaxZeroDataSigningKeys is how many active keys a workspace may have.
	MaxZeroDataSigningKeys = 5
)

// ZeroDataTokenRefusal is the JSON body of the 401 a required route answers a
// zero-rated request without a valid token with.
type ZeroDataTokenRefusal struct {
	// Error is always "zerodata_token_required".
	Error string `json:"error"`
	// Reason is why the token wasn't accepted: missing, malformed,
	// unknown_key, bad_signature, expired, not_yet_valid, lifetime_too_long,
	// wrong_gateway or bad_sub.
	Reason  string `json:"reason"`
	Message string `json:"message"`
}

// ── signing keys ──────────────────────────────────────────────────────────────

// ZeroDataSigningKey is one of a workspace's Ed25519 keys for signing
// #Zerodata tokens. The platform generates the pair and keeps only the public
// key.
type ZeroDataSigningKey struct {
	// Kid is the key's ID, which a token names in its header.
	Kid  string `json:"kid"`
	Name string `json:"name"`
	// Algorithm is always "EdDSA".
	Algorithm string `json:"alg"`
	// PublicKey is the raw 32-byte Ed25519 public key, base64url without
	// padding (the "x" of a JWK).
	PublicKey string `json:"public_key"`
	// CreatedBy is the slug of the member who created the key.
	CreatedBy string    `json:"created_by,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	// PrivateKey is the PKCS#8 PEM private key. It is set only in what Create
	// returns, and can't be read again.
	PrivateKey string `json:"private_key,omitempty"`
}

// ZeroDataKeys returns the client for the workspace's #Zerodata signing keys.
func (w *WorkspaceClient) ZeroDataKeys() *ZeroDataKeysClient {
	return &ZeroDataKeysClient{client: w.client, workspace: w.slug}
}

// ZeroDataKeysClient manages a workspace's #Zerodata signing keys. Listing is
// open to every workspace member; creating and revoking need the owner role.
type ZeroDataKeysClient struct {
	client    *Client
	workspace string
}

func (k *ZeroDataKeysClient) base() string {
	return fmt.Sprintf("/v1/workspaces/%s/zerodata/keys", k.workspace)
}

// List returns the workspace's active keys, without their private keys.
func (k *ZeroDataKeysClient) List(ctx context.Context) ([]ZeroDataSigningKey, error) {
	var out struct {
		Keys []ZeroDataSigningKey `json:"keys"`
	}
	if err := k.client.get(ctx, k.base(), &out); err != nil {
		return nil, err
	}
	return out.Keys, nil
}

// Create generates a key pair named name (at most 64 characters; it may be
// empty). The result's PrivateKey is the only copy: store it in your backend's
// secrets. A workspace may have MaxZeroDataSigningKeys active keys.
func (k *ZeroDataKeysClient) Create(ctx context.Context, name string) (*ZeroDataSigningKey, error) {
	var key ZeroDataSigningKey
	if err := k.client.post(ctx, k.base(), map[string]string{"name": name}, &key); err != nil {
		return nil, err
	}
	return &key, nil
}

// Revoke revokes a key. Tokens it signed stop working within a minute,
// including on required routes, so sign new ones with another key first.
func (k *ZeroDataKeysClient) Revoke(ctx context.Context, kid string) error {
	return k.client.delete(ctx, k.base()+"/"+url.PathEscape(kid), nil)
}

// ── usage ─────────────────────────────────────────────────────────────────────

// ZeroDataUsers is an HTTP gateway's users over a range of UTC days, most
// zero-rated bytes first. Users are those with a valid #Zerodata token on a
// route that checks tokens.
type ZeroDataUsers struct {
	From string `json:"from"`
	To   string `json:"to"`
	// Total is how many users there were, of whom Users is the top Limit.
	Total int64                 `json:"total"`
	Users []ZeroDataUserSummary `json:"users"`
}

// ZeroDataUserSummary is one user's totals in ZeroDataUsers.
type ZeroDataUserSummary struct {
	// UserRef is the sub of the user's tokens.
	UserRef string `json:"user_ref"`
	// ZeroRatedBytes is what the user's mobile network didn't charge them for.
	ZeroRatedBytes int64 `json:"zero_rated_bytes"`
	// OtherBytes is everything else: other networks, Wi-Fi, or a domain off
	// the zero-rated edge.
	OtherBytes int64     `json:"other_bytes"`
	Requests   int64     `json:"requests"`
	LastSeen   time.Time `json:"last_seen"`
}

// ZeroDataUserUsage is one user's traffic through a gateway over a range of
// UTC days.
type ZeroDataUserUsage struct {
	UserRef        string            `json:"user_ref"`
	From           string            `json:"from"`
	To             string            `json:"to"`
	ZeroRatedBytes int64             `json:"zero_rated_bytes"`
	OtherBytes     int64             `json:"other_bytes"`
	Requests       int64             `json:"requests"`
	Days           []ZeroDataUserDay `json:"days"`
}

// ZeroDataUserDay is one user's traffic on one UTC day (YYYY-MM-DD).
type ZeroDataUserDay struct {
	Day            string                       `json:"day"`
	ZeroRatedBytes int64                        `json:"zero_rated_bytes"`
	OtherBytes     int64                        `json:"other_bytes"`
	Requests       int64                        `json:"requests"`
	Carriers       []ZeroDataUserCarrierTraffic `json:"carriers"`
}

// ZeroDataUserCarrierTraffic is the part of a user's day from one mobile
// network, such as "mtn_nigeria", or "default" for any other.
type ZeroDataUserCarrierTraffic struct {
	Carrier   string `json:"carrier"`
	ZeroRated bool   `json:"zero_rated"`
	BytesIn   int64  `json:"bytes_in"`
	BytesOut  int64  `json:"bytes_out"`
	Requests  int64  `json:"requests"`
}

// ZeroDataUsageRange is a range of UTC days, as YYYY-MM-DD, of at most 400
// days, which is as long as usage is kept. Empty fields take each call's
// default.
type ZeroDataUsageRange struct {
	From string
	To   string
}

func (r ZeroDataUsageRange) query(q url.Values) {
	if r.From != "" {
		q.Set("from", r.From)
	}
	if r.To != "" {
		q.Set("to", r.To)
	}
}

// ZeroDataUsers returns an HTTP gateway's users with the most zero-rated
// data, over the given days (default today), at most limit of them (default
// 50, at most 500; 0 for the default). Usage is updated every minute.
func (s *ServicesClient) ZeroDataUsers(ctx context.Context, svcSlug string, days ZeroDataUsageRange, limit int) (*ZeroDataUsers, error) {
	q := url.Values{}
	days.query(q)
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	path := s.svcPath(svcSlug) + "/zerodata/users"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	var v ZeroDataUsers
	if err := s.client.get(ctx, path, &v); err != nil {
		return nil, err
	}
	return &v, nil
}

// ZeroDataUserUsage returns one user's traffic through an HTTP gateway, per
// day, over the given days (default the last 30).
func (s *ServicesClient) ZeroDataUserUsage(ctx context.Context, svcSlug, userRef string, days ZeroDataUsageRange) (*ZeroDataUserUsage, error) {
	if userRef == "" {
		return nil, errors.New("user ref is required")
	}
	q := url.Values{"user_ref": {userRef}}
	days.query(q)
	var v ZeroDataUserUsage
	if err := s.client.get(ctx, s.svcPath(svcSlug)+"/zerodata/usage?"+q.Encode(), &v); err != nil {
		return nil, err
	}
	return &v, nil
}

// ── signing ───────────────────────────────────────────────────────────────────

// ZeroDataTokenSigner signs #Zerodata tokens with a workspace signing key. It
// works offline: run it in your backend, never in your app, which would give
// the private key away.
type ZeroDataTokenSigner struct {
	kid string
	key ed25519.PrivateKey
	now func() time.Time
}

// NewZeroDataTokenSigner reads the PKCS#8 PEM private key that
// ZeroDataKeysClient.Create returned for the key kid.
func NewZeroDataTokenSigner(kid string, privateKeyPEM []byte) (*ZeroDataTokenSigner, error) {
	if kid == "" {
		return nil, errors.New("key ID is required")
	}
	block, _ := pem.Decode(privateKeyPEM)
	if block == nil || block.Type != "PRIVATE KEY" {
		return nil, errors.New("not a PKCS#8 PEM private key")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("read private key: %w", err)
	}
	key, ok := parsed.(ed25519.PrivateKey)
	if !ok {
		return nil, errors.New("not an Ed25519 private key")
	}
	return &ZeroDataTokenSigner{kid: kid, key: key, now: time.Now}, nil
}

// Sign returns a token for the user userRef on the HTTP gateway gatewaySlug,
// valid for ttl (at most MaxZeroDataTokenLifetime). userRef is your own ID for
// the user, at most MaxZeroDataUserRef bytes; it is stored with their usage,
// so don't use a phone number or an email address.
func (s *ZeroDataTokenSigner) Sign(gatewaySlug, userRef string, ttl time.Duration) (string, error) {
	switch {
	case gatewaySlug == "":
		return "", errors.New("gateway slug is required")
	case userRef == "" || len(userRef) > MaxZeroDataUserRef:
		return "", fmt.Errorf("user ref must be 1 to %d bytes", MaxZeroDataUserRef)
	case ttl <= 0 || ttl > MaxZeroDataTokenLifetime:
		return "", fmt.Errorf("lifetime must be more than 0 and at most %s", MaxZeroDataTokenLifetime)
	}
	now := s.now()
	header, _ := json.Marshal(map[string]string{"alg": "EdDSA", "typ": "JWT", "kid": s.kid})
	claims, _ := json.Marshal(map[string]any{
		"sub": userRef,
		"gw":  gatewaySlug,
		"iat": now.Unix(),
		"exp": now.Add(ttl).Unix(),
	})
	enc := base64.RawURLEncoding
	signed := enc.EncodeToString(header) + "." + enc.EncodeToString(claims)
	return signed + "." + enc.EncodeToString(ed25519.Sign(s.key, []byte(signed))), nil
}

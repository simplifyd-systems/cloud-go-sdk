package cloud

import (
	"context"
	"net/url"
	"time"
)

// Workspace token scopes.
const (
	// WorkspaceTokenScopeDomains searches, buys, renews and manages domains.
	WorkspaceTokenScopeDomains = "domains"
	// WorkspaceTokenScopeDNS manages records and traffic policies. A token
	// can't add or remove zones.
	WorkspaceTokenScopeDNS = "dns"
)

// WorkspaceToken is an API token for a workspace's domains and DNS (sk_ws_*).
// It acts as the member who created it, and stops working if they leave.
// Pass its Key to WithToken to use it.
type WorkspaceToken struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
	// Scopes are the WorkspaceTokenScope values it was given.
	Scopes []string `json:"scopes"`
	// Key is the full token. It is only present in what Create returns.
	Key       string `json:"key,omitempty"`
	MaskedKey string `json:"masked_key"`
	CreatedBy *struct {
		Slug string `json:"slug"`
		Name string `json:"name"`
	} `json:"created_by,omitempty"`
	LastUsedAt *time.Time `json:"last_used_at"`
	CreatedAt  time.Time  `json:"created_at"`
}

// WorkspaceTokensClient manages a workspace's API tokens. Creating and
// deleting need the owner role. Obtain one via Workspace(slug).Tokens().
type WorkspaceTokensClient struct {
	client *Client
	path   string
}

// Tokens returns a client for the workspace's API tokens. A project's own
// tokens are under ProjectClient.Tokens.
func (w *WorkspaceClient) Tokens() *WorkspaceTokensClient {
	return &WorkspaceTokensClient{client: w.client, path: w.base() + "/tokens"}
}

// List returns the workspace's tokens, without their keys.
func (t *WorkspaceTokensClient) List(ctx context.Context) ([]WorkspaceToken, error) {
	var out struct {
		Tokens []WorkspaceToken `json:"tokens"`
	}
	if err := t.client.get(ctx, t.path, &out); err != nil {
		return nil, err
	}
	return out.Tokens, nil
}

// Create makes a token with the given scopes, or with every scope when none
// are given. The result's Key is the only copy: store it securely.
func (t *WorkspaceTokensClient) Create(ctx context.Context, name string, scopes ...string) (*WorkspaceToken, error) {
	in := struct {
		Name   string   `json:"name"`
		Scopes []string `json:"scopes,omitempty"`
	}{name, scopes}
	var out struct {
		Token WorkspaceToken `json:"token"`
	}
	if err := t.client.post(ctx, t.path, in, &out); err != nil {
		return nil, err
	}
	return &out.Token, nil
}

// Delete revokes a token.
func (t *WorkspaceTokensClient) Delete(ctx context.Context, tokenSlug string) error {
	return t.client.delete(ctx, t.path+"/"+url.PathEscape(tokenSlug), nil)
}

// WorkspaceBalance is a workspace's wallet balance.
type WorkspaceBalance struct {
	// Workspace is the workspace's slug.
	Workspace string `json:"workspace"`
	// Balance is in ten-thousandths of the currency's major unit (₦1 is
	// 10,000), the unit domain prices are quoted in.
	Balance  int64  `json:"balance"`
	Currency string `json:"currency"`
	// Suspended is whether billing has suspended the workspace.
	Suspended bool `json:"suspended"`
	// NegativeBalanceAllowed is whether the workspace may spend below zero.
	NegativeBalanceAllowed bool `json:"negative_balance_allowed"`
}

// Balance returns the workspace's wallet balance. A workspace token can read
// it whatever its scopes.
func (w *WorkspaceClient) Balance(ctx context.Context) (*WorkspaceBalance, error) {
	var out WorkspaceBalance
	if err := w.client.get(ctx, w.base()+"/balance", &out); err != nil {
		return nil, err
	}
	return &out, nil
}

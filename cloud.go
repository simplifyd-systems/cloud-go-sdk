// Package cloud is the official Go SDK for the Simplifyd Cloud API.
// It lets you manage workspaces, projects, environments, and services
// programmatically — ideal for CI/CD pipelines and infrastructure automation.
//
// # Quick start
//
//	client := cloud.NewClient(cloud.WithToken("sk_proj_..."))
//
//	svc, err := client.
//	    Workspace("my-ws").
//	    Project("my-proj").
//	    Env("production").
//	    Services().
//	    Get(ctx, "api-server")
package cloud

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// DefaultBaseURL is the Simplifyd Cloud API endpoint.
const DefaultBaseURL = "https://api.cloud.simplifyd.com"

// Version is the SDK's own version, used to build the default User-Agent.
// Keep it in step with the module's release tag — it is what the API sees when
// a caller does not override it. A program with a build-time version of its own
// should send that instead, via WithUserAgent.
const Version = "0.1.20"

// DefaultUserAgent identifies SDK traffic to the API.
//
// It matters beyond politeness: a session opened with an email and password is
// recorded and shown to the user in account settings, and a request with no
// User-Agent is listed there as an unrecognised device. Naming the client is
// what lets someone reviewing their sessions tell their own command line apart
// from a browser they do not recognise.
var DefaultUserAgent = "edge-cli/" + Version

// Client is the Simplifyd Cloud API client.
// Use NewClient to construct one.
type Client struct {
	baseURL    string
	token      string
	userAgent  string
	httpClient *http.Client
}

// Option is a functional option for configuring a Client.
type Option func(*Client)

// WithToken sets the authentication token.
// Accepts JWT bearer tokens (from Login), project tokens (sk_proj_*) and
// workspace tokens (sk_ws_*).
func WithToken(token string) Option {
	return func(c *Client) { c.token = token }
}

// WithBaseURL overrides the default API base URL.
func WithBaseURL(url string) Option {
	return func(c *Client) { c.baseURL = strings.TrimRight(url, "/") }
}

// WithUserAgent overrides the User-Agent sent with every request.
//
// Callers that are not the CLI should set this — the MCP server and the
// Terraform provider both embed this SDK, and traffic from either is misread as
// a command line otherwise. Include a version: "cloud-mcp/1.4.0".
func WithUserAgent(ua string) Option {
	return func(c *Client) { c.userAgent = ua }
}

// WithHTTPClient replaces the default http.Client used for all requests.
func WithHTTPClient(hc *http.Client) Option {
	return func(c *Client) { c.httpClient = hc }
}

// WithTimeout sets the HTTP request timeout (default: 30s).
// Has no effect if WithHTTPClient was also provided.
func WithTimeout(d time.Duration) Option {
	return func(c *Client) { c.httpClient.Timeout = d }
}

// NewClient creates a Simplifyd Cloud client.
//
//	client := cloud.NewClient(
//	    cloud.WithToken(os.Getenv("CLOUD_TOKEN")),
//	    cloud.WithBaseURL("https://api.cloud.simplifyd.com"),
//	)
func NewClient(opts ...Option) *Client {
	c := &Client{
		baseURL:    DefaultBaseURL,
		userAgent:  DefaultUserAgent,
		httpClient: &http.Client{Timeout: 30 * time.Second},
	}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

// ── top-level resource accessors ──────────────────────────────────────────────

// Workspace returns a WorkspaceClient scoped to the given workspace slug.
func (c *Client) Workspace(slug string) *WorkspaceClient {
	return &WorkspaceClient{client: c, slug: slug}
}

// ── auth & top-level operations ───────────────────────────────────────────────

// Login authenticates with email + password and returns a JWT plus the caller's
// active workspace/project/env slugs. The JWT can be passed to WithToken for
// subsequent client calls.
//
// An account with two-factor authentication enabled gets no JWT here: the
// response has MFARequired set and carries an MFAToken to finish with
// LoginMFA. Callers must check MFARequired before treating Token as a session,
// or they will store an empty credential.
func (c *Client) Login(ctx context.Context, email, password string) (*LoginResponse, error) {
	var resp LoginResponse
	err := c.post(ctx, "/v1/auth/accounts/login", loginRequest{Username: email, Password: password}, &resp)
	if err != nil {
		return nil, err
	}
	return &resp, nil
}

// StartLoginPush sends a sign-in approval request to the phones on an account
// whose login came back with MFARequired and "push" among its MFAMethods.
// Show the returned Number to the user, then poll with PollLoginPush.
func (c *Client) StartLoginPush(ctx context.Context, mfaToken string) (*PushChallenge, error) {
	var resp PushChallenge
	if err := c.post(ctx, "/v1/auth/accounts/login/mfa/push", map[string]string{"mfa_token": mfaToken}, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// PollLoginPush checks a sign-in approval. It returns the finished login with
// state PushApproved — exactly once — or a nil response with PushPending,
// PushDenied or PushExpired.
func (c *Client) PollLoginPush(ctx context.Context, challenge *PushChallenge, mfaToken string) (*LoginResponse, string, error) {
	var resp struct {
		LoginResponse
		Status string `json:"status"`
	}
	err := c.post(ctx, "/v1/auth/accounts/login/mfa/push/"+url.PathEscape(challenge.ChallengeID),
		map[string]string{"mfa_token": mfaToken, "poll_token": challenge.PollToken}, &resp)
	var apiErr *APIError
	switch {
	case err == nil && resp.Token != "":
		return &resp.LoginResponse, PushApproved, nil
	case err == nil:
		return nil, PushPending, nil
	case errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusForbidden:
		return nil, PushDenied, nil
	case errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusGone:
		return nil, PushExpired, nil
	default:
		return nil, "", err
	}
}

// LoginMFA completes a login that came back with MFARequired, exchanging the
// MFAToken from Login and a TOTP or recovery code for a session JWT.
//
// The MFAToken is valid for five minutes, so a rejected code can be retried
// against the same token without repeating the password step.
func (c *Client) LoginMFA(ctx context.Context, mfaToken, code string) (*LoginResponse, error) {
	var resp LoginResponse
	err := c.post(ctx, "/v1/auth/accounts/login/mfa", loginMFARequest{MFAToken: mfaToken, Code: code}, &resp)
	if err != nil {
		return nil, err
	}
	return &resp, nil
}

// Me returns the currently authenticated user.
func (c *Client) Me(ctx context.Context) (*User, error) {
	var u User
	if err := c.get(ctx, "/v1/auth/me", &u); err != nil {
		return nil, err
	}
	return &u, nil
}

// TokenScope describes what the credential in use is allowed to act on.
//
// A project token (sk_proj_*) is bound to one workspace and project at creation
// time, and optionally to a single environment. Callers can use this to avoid
// asking the user to restate coordinates the token already pins.
type TokenScope struct {
	// Kind is "user", "project_token", "workspace_token", or "oauth".
	Kind string `json:"kind"`
	// Workspace is set for project and workspace tokens; Project and Env only
	// for project tokens. All are slugs.
	// Env is empty when the token is project-scoped rather than env-scoped.
	Workspace     string `json:"workspace"`
	WorkspaceName string `json:"workspace_name"`
	Project       string `json:"project"`
	Env           string `json:"env"`
}

// IsProjectToken reports whether the credential is a project token, and so
// carries a usable Workspace and Project.
func (s TokenScope) IsProjectToken() bool { return s.Kind == "project_token" }

// TokenScope returns the scope bound to the credential the client is using.
func (c *Client) TokenScope(ctx context.Context) (*TokenScope, error) {
	var s TokenScope
	if err := c.get(ctx, "/v1/auth/scope", &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// ListWorkspaces returns all workspaces the authenticated user belongs to.
func (c *Client) ListWorkspaces(ctx context.Context) ([]Workspace, error) {
	var ws []Workspace
	if err := c.get(ctx, "/v1/workspaces", &ws); err != nil {
		return nil, err
	}
	return ws, nil
}

// CreateWorkspace creates a new workspace.
func (c *Client) CreateWorkspace(ctx context.Context, name string) (*Workspace, error) {
	var ws Workspace
	if err := c.post(ctx, "/v1/workspaces", createNameRequest{Name: name}, &ws); err != nil {
		return nil, err
	}
	return &ws, nil
}

// ── transport ─────────────────────────────────────────────────────────────────

func (c *Client) newRequest(ctx context.Context, method, path string, body interface{}) (*http.Request, error) {
	var bodyReader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("marshaling request body: %w", err)
		}
		bodyReader = bytes.NewReader(data)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bodyReader)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	if c.userAgent != "" {
		req.Header.Set("User-Agent", c.userAgent)
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	return req, nil
}

func (c *Client) doRequest(req *http.Request, out interface{}) error {
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("reading response: %w", err)
	}

	if resp.StatusCode >= 400 {
		var apiErr APIError
		if json.Unmarshal(bodyBytes, &apiErr) == nil && apiErr.Message != "" {
			apiErr.StatusCode = resp.StatusCode
			apiErr.body = bodyBytes
			return &apiErr
		}
		return &APIError{
			StatusCode: resp.StatusCode,
			Message:    fmt.Sprintf("HTTP %d: %s", resp.StatusCode, string(bodyBytes)),
		}
	}

	if out != nil && len(bodyBytes) > 0 {
		if err := json.Unmarshal(bodyBytes, out); err != nil {
			return fmt.Errorf("parsing response: %w", err)
		}
	}
	return nil
}

func (c *Client) get(ctx context.Context, path string, out interface{}) error {
	req, err := c.newRequest(ctx, http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	return c.doRequest(req, out)
}

// getRaw returns the response body untouched.
//
// Needed for endpoints that serve a file rather than the usual JSON envelope —
// a kubeconfig, most obviously, which the caller writes to disk verbatim.
func (c *Client) getRaw(ctx context.Context, path string) ([]byte, error) {
	req, err := c.newRequest(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("reading response: %w", err)
	}
	if resp.StatusCode >= 400 {
		var apiErr APIError
		if json.Unmarshal(body, &apiErr) == nil && apiErr.Message != "" {
			apiErr.StatusCode = resp.StatusCode
			return nil, &apiErr
		}
		return nil, &APIError{
			StatusCode: resp.StatusCode,
			Message:    fmt.Sprintf("HTTP %d: %s", resp.StatusCode, string(body)),
		}
	}
	return body, nil
}

func (c *Client) post(ctx context.Context, path string, body, out interface{}) error {
	req, err := c.newRequest(ctx, http.MethodPost, path, body)
	if err != nil {
		return err
	}
	return c.doRequest(req, out)
}

func (c *Client) put(ctx context.Context, path string, body, out interface{}) error {
	req, err := c.newRequest(ctx, http.MethodPut, path, body)
	if err != nil {
		return err
	}
	return c.doRequest(req, out)
}

func (c *Client) patch(ctx context.Context, path string, body, out interface{}) error {
	req, err := c.newRequest(ctx, http.MethodPatch, path, body)
	if err != nil {
		return err
	}
	return c.doRequest(req, out)
}

func (c *Client) delete(ctx context.Context, path string, out interface{}) error {
	req, err := c.newRequest(ctx, http.MethodDelete, path, nil)
	if err != nil {
		return err
	}
	return c.doRequest(req, out)
}

// streamLines performs a GET with Accept: text/event-stream and calls fn for
// every "data: ..." line until the stream ends or ctx is cancelled.
func (c *Client) streamLines(ctx context.Context, path string, fn func(string)) error {
	// Use a separate client with no timeout for streaming responses.
	sc := &Client{
		baseURL:    c.baseURL,
		token:      c.token,
		userAgent:  c.userAgent,
		httpClient: &http.Client{},
	}
	req, err := sc.newRequest(ctx, http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/event-stream")

	resp, err := sc.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("stream request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		bodyBytes, _ := io.ReadAll(resp.Body)
		var apiErr APIError
		if json.Unmarshal(bodyBytes, &apiErr) == nil && apiErr.Message != "" {
			apiErr.StatusCode = resp.StatusCode
			return &apiErr
		}
		return &APIError{
			StatusCode: resp.StatusCode,
			Message:    fmt.Sprintf("HTTP %d: %s", resp.StatusCode, string(bodyBytes)),
		}
	}

	scanner := bufio.NewScanner(resp.Body)
	done := make(chan error, 1)
	go func() {
		for scanner.Scan() {
			line := scanner.Text()
			if strings.HasPrefix(line, "data: ") {
				fn(strings.TrimPrefix(line, "data: "))
			}
		}
		done <- scanner.Err()
	}()

	select {
	case <-ctx.Done():
		return nil
	case err := <-done:
		return err
	}
}

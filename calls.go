package cloud

import (
	"context"
	"time"
)

// Realtime Communication services carry voice and video calls.
//
// Creating one makes a key. A backend uses it to get join tokens for its users
// from APIURL, and the users' apps connect to URL with them. Other services in
// the environment reach the key through the variables the service publishes,
// ${{calls.RTC_URL}} and the rest, named after the service.

// CallsInput configures a Realtime Communication service on creation.
type CallsInput struct {
	Name string `json:"name,omitempty"`
}

// CallsConfig is a Realtime Communication service as the API returns it.
type CallsConfig struct {
	// URL is what apps connect to, over WebSocket.
	URL string `json:"url"`
	// APIURL is where a backend asks for join tokens.
	APIURL string `json:"api_url"`
	// APIKey identifies the key. Its secret is read with
	// CallsClient.Credentials.
	APIKey string `json:"api_key"`
	// Suspended is set while the workspace is suspended for lack of credit.
	Suspended bool `json:"suspended"`
}

// CallsCredentials is a Realtime Communication service's key with its secret.
type CallsCredentials struct {
	URL       string `json:"url"`
	APIURL    string `json:"api_url"`
	APIKey    string `json:"api_key"`
	APISecret string `json:"api_secret"`
}

// CallsUsageDay is one UTC day of a Realtime Communication service's usage.
type CallsUsageDay struct {
	Day                time.Time `json:"day"`
	ParticipantMinutes float64   `json:"participant_minutes"`
	RoomMinutes        float64   `json:"room_minutes"`
	PeakParticipants   int32     `json:"peak_participants"`
	// BandwidthBytes is media sent to participants, and BandwidthUpBytes
	// media received from them.
	BandwidthBytes   int64   `json:"bandwidth_bytes"`
	BandwidthUpBytes int64   `json:"bandwidth_up_bytes"`
	RecordingMinutes float64 `json:"recording_minutes"`
}

// CallsClient manages a Realtime Communication service's key and reads its
// usage. Obtain one via Services().Calls(svcSlug).
type CallsClient struct {
	client *Client
	path   string
}

// Calls returns a client for a Realtime Communication service.
func (s *ServicesClient) Calls(svcSlug string) *CallsClient {
	return &CallsClient{client: s.client, path: s.svcPath(svcSlug) + "/calls"}
}

// Credentials returns the service's key and its secret, for a backend hosted
// elsewhere.
func (c *CallsClient) Credentials(ctx context.Context) (*CallsCredentials, error) {
	var out CallsCredentials
	if err := c.client.post(ctx, c.path+"/credentials/reveal", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// RotateKey replaces the service's key and revokes the old one. Services that
// reference its variables keep the old key until they are redeployed.
func (c *CallsClient) RotateKey(ctx context.Context) (*CallsCredentials, error) {
	var out CallsCredentials
	if err := c.client.post(ctx, c.path+"/key/rotate", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Usage returns the last 30 days of usage, newest first.
func (c *CallsClient) Usage(ctx context.Context) ([]CallsUsageDay, error) {
	var out struct {
		Days []CallsUsageDay `json:"days"`
	}
	if err := c.client.get(ctx, c.path+"/usage", &out); err != nil {
		return nil, err
	}
	return out.Days, nil
}

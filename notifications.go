package cloud

import (
	"context"
	"net/url"
)

// NotificationLevel is which deploy and build outcomes are sent.
type NotificationLevel string

const (
	NotifyAll      NotificationLevel = "all"
	NotifyFailures NotificationLevel = "failures"
	NotifyNone     NotificationLevel = "none"
	// NotifyDefault, for one service, follows the workspace's DefaultLevel.
	NotifyDefault NotificationLevel = ""
)

// NotificationSettings is where a workspace hears about deploys and builds,
// and which of them.
type NotificationSettings struct {
	EmailEnabled      bool              `json:"email_enabled"`
	TownsquareEnabled bool              `json:"townsquare_enabled"`
	DefaultLevel      NotificationLevel `json:"default_level"`
	// TownsquareAvailable is whether the workspace can connect Townsquare,
	// and TownsquareConnected whether it has.
	TownsquareAvailable bool `json:"townsquare_available"`
	TownsquareConnected bool `json:"townsquare_connected"`
	// Services are the workspace's services with their own levels.
	Services []ServiceNotificationLevel `json:"services"`
}

// ServiceNotificationLevel is one service's level.
type ServiceNotificationLevel struct {
	Slug        string `json:"slug"`
	Name        string `json:"name"`
	Type        string `json:"type"`
	ProjectName string `json:"project_name"`
	EnvName     string `json:"env_name"`
	// Level is NotifyDefault for a service that follows the workspace.
	Level NotificationLevel `json:"level"`
}

// UpdateNotificationsInput replaces a workspace's notification settings: every
// field is set, so a false or empty one is not left as it was.
type UpdateNotificationsInput struct {
	EmailEnabled      bool `json:"email_enabled"`
	TownsquareEnabled bool `json:"townsquare_enabled"`
	// DefaultLevel is NotifyAll, NotifyFailures or NotifyNone.
	DefaultLevel NotificationLevel `json:"default_level"`
}

// TownsquareLink is a link into the workspace's Townsquare alerts room.
type TownsquareLink struct {
	// Action is "invite" for somebody joining for the first time, and "open"
	// for somebody already in the room.
	Action    string `json:"action"`
	URL       string `json:"url"`
	ExpiresAt string `json:"expires_at,omitempty"`
	RoomID    string `json:"room_id"`
}

// NotificationsClient manages a workspace's notification settings. Any member
// can read them; changes need the owner or developer role. Project tokens are
// refused. Obtain one via Workspace(slug).Notifications().
type NotificationsClient struct {
	client *Client
	path   string
}

// Notifications returns a client for the workspace's notification settings.
func (w *WorkspaceClient) Notifications() *NotificationsClient {
	return &NotificationsClient{client: w.client, path: w.base() + "/notifications"}
}

// Get returns the notification settings.
func (n *NotificationsClient) Get(ctx context.Context) (*NotificationSettings, error) {
	var out NotificationSettings
	if err := n.client.get(ctx, n.path, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Update replaces the workspace's settings. Services' own levels stay.
func (n *NotificationsClient) Update(ctx context.Context, in UpdateNotificationsInput) error {
	return n.client.put(ctx, n.path, in, nil)
}

// SetServiceLevel sets which notifications one service sends. NotifyDefault
// has it follow the workspace again.
func (n *NotificationsClient) SetServiceLevel(ctx context.Context, svcSlug string, level NotificationLevel) error {
	return n.client.put(ctx, n.path+"/services/"+url.PathEscape(svcSlug), map[string]NotificationLevel{"level": level}, nil)
}

// ConnectTownsquare turns on notifications in Townsquare and returns a link
// into the workspace's alerts room for the calling user.
func (n *NotificationsClient) ConnectTownsquare(ctx context.Context) (*TownsquareLink, error) {
	var out TownsquareLink
	if err := n.client.post(ctx, n.path+"/townsquare", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

package cloud

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"time"
)

// Deploying from GitHub builds a repository on Simplifyd Cloud: a Laravel app
// into services, or a static site into a release. Pushes to the chosen branch
// build again. Building is charged by the second.
//
// It needs a signed-in user who is an owner or developer, and who has
// connected GitHub: GitHubClient.Repositories lists what they can deploy, and
// GitHubClient.Connect starts connecting.

// ErrGitHubConnectionPending is returned by GitHubClient.ConnectionRepositories
// until the user has approved the connection on GitHub.
var ErrGitHubConnectionPending = errors.New("the GitHub connection has not been approved yet")

// Statuses of a build.
const (
	BuildQueued     = "queued"
	BuildBuilding   = "building"
	BuildReleasing  = "releasing"
	BuildSucceeded  = "succeeded"
	BuildFailed     = "failed"
	BuildSuperseded = "superseded"
)

// GitHubConnection is a connection to GitHub waiting for the user's approval.
type GitHubConnection struct {
	ID string `json:"id"`
	// AuthorizeURL is where the user approves the connection, within 20
	// minutes. InstallationURL is where they choose which repositories
	// Simplifyd Cloud may read.
	AuthorizeURL    string `json:"authorize_url"`
	InstallationURL string `json:"installation_url"`
}

// GitHubRepositories is what the user's saved GitHub connection can see.
type GitHubRepositories struct {
	// Connected is false when the user has no saved connection.
	Connected       bool               `json:"connected"`
	InstallationURL string             `json:"installation_url"`
	Repositories    []GitHubRepository `json:"repositories"`
}

// GitHubRepository is a repository that can be deployed.
type GitHubRepository struct {
	ID            int64  `json:"id"`
	Installation  int64  `json:"installation"`
	FullName      string `json:"full_name"`
	DefaultBranch string `json:"default_branch"`
	Private       bool   `json:"private"`
}

// Select picks the repository's branch and directory to build. An empty branch
// is the default one, and an empty directory the repository's root.
func (r GitHubRepository) Select(branch, directory string) GitHubSelection {
	return GitHubSelection{RepositoryID: r.ID, Installation: r.Installation, Branch: branch, Directory: directory}
}

// GitHubSelection is a directory of a branch of a repository.
type GitHubSelection struct {
	// Connection is a GitHubConnection's ID. Empty uses the user's saved
	// connection.
	Connection   string `json:"connection,omitempty"`
	RepositoryID int64  `json:"repository_id"`
	Installation int64  `json:"installation"`
	Branch       string `json:"branch,omitempty"`
	Directory    string `json:"directory,omitempty"`
}

// GitHubDetection is what was found in a repository, with suggested build
// settings for a static site.
type GitHubDetection struct {
	// Framework is "laravel" for a Laravel app.
	Framework       string `json:"framework"`
	InstallCommand  string `json:"install_command,omitempty"`
	BuildCommand    string `json:"build_command,omitempty"`
	OutputDirectory string `json:"output_directory,omitempty"`
	SPAFallback     bool   `json:"spa_fallback"`
	// Commit is the branch's latest commit.
	Commit         string `json:"commit"`
	PHPRequirement string `json:"php_requirement,omitempty"`
	// Missing lists files a Laravel app must commit before it can deploy.
	Missing []string `json:"missing,omitempty"`
	Message string   `json:"message,omitempty"`
}

// DeployLaravelInput deploys a Laravel app from GitHub.
type DeployLaravelInput struct {
	GitHubSelection
	// Name names the app's service.
	Name string `json:"name"`
	// PHPVersion is "8.3", "8.4" or "8.5".
	PHPVersion string `json:"php_version"`
	// Commit, when set, refuses the deploy if the branch has moved past it.
	// Pass GitHubDetection.Commit.
	Commit string `json:"commit,omitempty"`
	// AppKey is the app's APP_KEY. One is made when it is empty.
	AppKey string `json:"app_key,omitempty"`
	// Database is ServiceTypePostgres or ServiceTypeMySQL.
	Database ServiceType `json:"database,omitempty"`
	// MySQLDatabase names the database, for ServiceTypeMySQL.
	MySQLDatabase string `json:"mysql_database,omitempty"`
	// HealthPath is the path checked before a new version takes traffic.
	HealthPath string `json:"health_path,omitempty"`
	// Worker and Scheduler add services for queued jobs and scheduled tasks.
	Worker    bool `json:"worker"`
	Scheduler bool `json:"scheduler"`
	// Migrations runs database migrations on each deploy.
	Migrations bool `json:"migrations"`
	// Redis, Bucket and Email add those services and connect the app to them.
	Redis  bool `json:"redis"`
	Bucket bool `json:"bucket"`
	Email  bool `json:"email"`
}

// GitHubBuild is a build of a Laravel app.
type GitHubBuild struct {
	ID         string `json:"id"`
	Source     string `json:"source"`
	Name       string `json:"name"`
	Repository string `json:"repository"`
	Commit     string `json:"commit"`
	// Status is one of the Build statuses.
	Status    string    `json:"status"`
	Message   string    `json:"message,omitempty"`
	URL       string    `json:"url,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// GitHubClient deploys from GitHub into an environment.
// Obtain one via Env(slug).GitHub().
type GitHubClient struct {
	client *Client
	path   string
}

// GitHub returns a client for deploying from GitHub into the environment.
func (e *EnvClient) GitHub() *GitHubClient {
	return &GitHubClient{client: e.client, path: e.base() + "/github-deployments"}
}

// Repositories lists the repositories the user's saved GitHub connection can
// see. With none saved, Connected is false: call Connect.
func (g *GitHubClient) Repositories(ctx context.Context) (*GitHubRepositories, error) {
	var out GitHubRepositories
	if err := g.client.get(ctx, g.path+"/repositories", &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Connect starts connecting to GitHub. Send the user to AuthorizeURL, then
// poll ConnectionRepositories with the connection's ID.
func (g *GitHubClient) Connect(ctx context.Context) (*GitHubConnection, error) {
	var out GitHubConnection
	if err := g.client.post(ctx, g.path+"/connect", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ConnectionRepositories lists the repositories a connection can see, or
// returns ErrGitHubConnectionPending until the user has approved it.
func (g *GitHubClient) ConnectionRepositories(ctx context.Context, connectionID string) ([]GitHubRepository, error) {
	var raw json.RawMessage
	if err := g.client.get(ctx, g.path+"/connections/"+url.PathEscape(connectionID)+"/repositories", &raw); err != nil {
		return nil, err
	}
	// The list is an array; a connection still waiting is {"pending": true}.
	var waiting struct {
		Pending bool `json:"pending"`
	}
	if json.Unmarshal(raw, &waiting) == nil && waiting.Pending {
		return nil, ErrGitHubConnectionPending
	}
	var repos []GitHubRepository
	if err := json.Unmarshal(raw, &repos); err != nil {
		return nil, err
	}
	return repos, nil
}

// Detect looks at a repository and suggests how to deploy it. It can take up
// to 45 seconds, longer than the client's default timeout: see WithTimeout.
func (g *GitHubClient) Detect(ctx context.Context, sel GitHubSelection) (*GitHubDetection, error) {
	var out GitHubDetection
	if err := g.client.post(ctx, g.path+"/detect", sel, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeployLaravel builds and deploys a Laravel app, and returns the build's ID.
// Its services are created once the build succeeds. Like Detect, it can take
// up to 45 seconds to answer.
func (g *GitHubClient) DeployLaravel(ctx context.Context, in DeployLaravelInput) (string, error) {
	return g.build(ctx, g.path+"/import", in)
}

// Builds lists the environment's latest Laravel builds, newest first.
func (g *GitHubClient) Builds(ctx context.Context) ([]GitHubBuild, error) {
	var out []GitHubBuild
	if err := g.client.get(ctx, g.path, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// BuildLogs returns a Laravel build's log.
func (g *GitHubClient) BuildLogs(ctx context.Context, buildID string) (string, error) {
	return g.logs(ctx, g.path+"/"+url.PathEscape(buildID)+"/logs")
}

// RetryBuild builds a failed Laravel build again.
func (g *GitHubClient) RetryBuild(ctx context.Context, buildID string) error {
	return g.client.post(ctx, g.path+"/"+url.PathEscape(buildID)+"/retry", nil, nil)
}

// BuildPrice returns what a second of building costs, in ten-thousandths of a
// naira.
func (g *GitHubClient) BuildPrice(ctx context.Context) (int64, error) {
	var out struct {
		Rate int64 `json:"rate_centi_kobo_per_second"`
	}
	if err := g.client.get(ctx, g.path+"/build-pricing", &out); err != nil {
		return 0, err
	}
	return out.Rate, nil
}

func (g *GitHubClient) build(ctx context.Context, path string, in any) (string, error) {
	var out struct {
		ID string `json:"id"`
	}
	if err := g.client.post(ctx, path, in, &out); err != nil {
		return "", err
	}
	return out.ID, nil
}

func (g *GitHubClient) logs(ctx context.Context, path string) (string, error) {
	var out struct {
		Logs string `json:"logs"`
	}
	if err := g.client.get(ctx, path, &out); err != nil {
		return "", err
	}
	return out.Logs, nil
}

// ── static sites ──────────────────────────────────────────────────────────────

// StaticSiteSource is the repository a static site is built from.
type StaticSiteSource struct {
	Slug            string `json:"slug"`
	Repository      string `json:"repository"`
	Branch          string `json:"branch"`
	Directory       string `json:"directory"`
	InstallCommand  string `json:"install_command"`
	BuildCommand    string `json:"build_command"`
	OutputDirectory string `json:"output_directory"`
	NodeVersion     string `json:"node_version"`
	PreviewBranches bool   `json:"preview_branches"`
	// Enabled is false once the repository is disconnected.
	Enabled bool `json:"enabled"`
	// VariableNames are the build variables' names. Their values are never
	// returned.
	VariableNames []string `json:"variable_names"`
}

// ConnectStaticSiteSourceInput builds a static site from a repository.
type ConnectStaticSiteSourceInput struct {
	GitHubSelection
	InstallCommand string `json:"install_command,omitempty"`
	BuildCommand   string `json:"build_command,omitempty"`
	// OutputDirectory is where the build leaves the site, inside Directory,
	// such as "dist". Required.
	OutputDirectory string `json:"output_directory"`
	// NodeVersion is "22", the default, or "24".
	NodeVersion string `json:"node_version,omitempty"`
	// PreviewBranches also builds every other branch, as a preview release.
	PreviewBranches bool `json:"preview_branches"`
	// SPAFallback changes the site's single-page-app setting; nil keeps it.
	SPAFallback *bool `json:"spa_fallback,omitempty"`
	// Variables, when not nil, replaces every build variable; nil keeps them.
	Variables *map[string]string `json:"variables,omitempty"`
}

// StaticSiteBuild is a build of a static site from its repository.
type StaticSiteBuild struct {
	ID     string `json:"id"`
	Commit string `json:"commit"`
	Branch string `json:"branch"`
	// Preview is whether the build made a preview release, leaving production
	// as it was.
	Preview bool `json:"preview"`
	// Status is one of the Build statuses.
	Status    string    `json:"status"`
	Message   string    `json:"message,omitempty"`
	URL       string    `json:"url,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

func (g *GitHubClient) site(siteSlug string) string {
	return g.path + "/static-sites/" + url.PathEscape(siteSlug)
}

// StaticSiteSource returns the repository a static site is built from, or nil
// when it was never connected to one.
func (g *GitHubClient) StaticSiteSource(ctx context.Context, siteSlug string) (*StaticSiteSource, error) {
	var out struct {
		Source *StaticSiteSource `json:"source"`
	}
	if err := g.client.get(ctx, g.site(siteSlug)+"/source", &out); err != nil {
		return nil, err
	}
	return out.Source, nil
}

// ConnectStaticSiteSource builds a static site from a repository, now and on
// every push, and returns the first build's ID. A site already connected has
// its settings replaced. Like Detect, it can take up to 45 seconds to answer.
func (g *GitHubClient) ConnectStaticSiteSource(ctx context.Context, siteSlug string, in ConnectStaticSiteSourceInput) (string, error) {
	return g.build(ctx, g.site(siteSlug)+"/source", in)
}

// DisconnectStaticSiteSource stops building the site on pushes. What it serves
// stays.
func (g *GitHubClient) DisconnectStaticSiteSource(ctx context.Context, siteSlug string) error {
	return g.client.delete(ctx, g.site(siteSlug)+"/source", nil)
}

// StaticSiteBuilds lists a static site's latest builds, newest first.
func (g *GitHubClient) StaticSiteBuilds(ctx context.Context, siteSlug string) ([]StaticSiteBuild, error) {
	var out []StaticSiteBuild
	if err := g.client.get(ctx, g.site(siteSlug)+"/builds", &out); err != nil {
		return nil, err
	}
	return out, nil
}

// StaticSiteBuildLogs returns a static site build's log.
func (g *GitHubClient) StaticSiteBuildLogs(ctx context.Context, siteSlug, buildID string) (string, error) {
	return g.logs(ctx, g.site(siteSlug)+"/builds/"+url.PathEscape(buildID)+"/logs")
}

// RetryStaticSiteBuild builds a static site's failed build again.
func (g *GitHubClient) RetryStaticSiteBuild(ctx context.Context, siteSlug, buildID string) error {
	return g.client.post(ctx, g.site(siteSlug)+"/builds/"+url.PathEscape(buildID)+"/retry", nil, nil)
}

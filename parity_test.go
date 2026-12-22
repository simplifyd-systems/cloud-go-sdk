package cloud

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// recorder answers every request with a canned response and keeps the last
// request, so a test can check what a call sends and what it makes of the
// answer.
type recorder struct {
	status       int
	reply        string
	method, path string
	body         string
}

func newRecorder(t *testing.T) (*recorder, *Client) {
	t.Helper()
	rec := &recorder{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		rec.method, rec.path, rec.body = r.Method, r.URL.RequestURI(), string(b)
		if rec.status != 0 {
			w.WriteHeader(rec.status)
		}
		_, _ = io.WriteString(w, rec.reply)
	}))
	t.Cleanup(server.Close)
	return rec, NewClient(WithBaseURL(server.URL))
}

func ptr[T any](v T) *T { return &v }

// TestNewEndpoints checks the method, path and body each call sends.
func TestNewEndpoints(t *testing.T) {
	ctx := context.Background()
	rec, client := newRecorder(t)
	ws := client.Workspace("ws")
	env := ws.Project("p").Env("prod")
	services := env.Services()
	fw, in, site := services.Firewall("web"), services.SignIn("web", "port1"), services.StaticSite("site")
	dns, gh, calls, notify := ws.DNS(), env.GitHub(), services.Calls("rtc"), ws.Notifications()

	const e = "/v1/workspaces/ws/projects/p/envs/prod"
	const s = e + "/svcs"
	first := func(_ any, err error) error { return err }

	for _, tc := range []struct {
		name  string
		reply string
		call  func() error
		want  string
		body  string
	}{
		{"firewall get", `{}`, func() error { return first(fw.Get(ctx)) }, "GET " + s + "/web/firewall", ""},
		{"firewall mode only", `{}`, func() error { return first(fw.Update(ctx, UpdateFirewallInput{Mode: FirewallModeEnforce})) },
			"PUT " + s + "/web/firewall", `{"mode":"enforce"}`},
		{"firewall off, exclusions cleared", `{}`, func() error {
			return first(fw.Update(ctx, UpdateFirewallInput{Enabled: ptr(false), ManagedRules: &UpdateManagedRulesInput{Exclusions: &[]FirewallManagedExclusion{}}}))
		}, "PUT " + s + "/web/firewall", `{"enabled":false,"managed_rules":{"exclusions":[]}}`},
		{"firewall create rule", `{}`, func() error {
			return first(fw.CreateRule(ctx, FirewallRuleInput{Name: "r", Action: FirewallBlock, Match: FirewallMatch{Countries: []string{"NG"}}}))
		}, "POST " + s + "/web/firewall/rules", `{"name":"r","action":"block","match":{"countries":["NG"]}}`},
		{"firewall update rule", `{}`, func() error {
			return first(fw.UpdateRule(ctx, "id/1", FirewallRuleInput{Name: "r", Priority: ptr(int32(0)), Action: FirewallAllow, Enabled: ptr(false)}))
		}, "PUT " + s + "/web/firewall/rules/id%2F1", `{"name":"r","priority":0,"action":"allow","enabled":false,"match":{}}`},
		{"firewall delete rule", `{"success":true}`, func() error { return fw.DeleteRule(ctx, "id") }, "DELETE " + s + "/web/firewall/rules/id", ""},
		{"firewall events", `{}`, func() error { return first(fw.Events(ctx, FirewallEventQuery{})) }, "GET " + s + "/web/firewall/events", ""},
		{"firewall events range", `{}`, func() error {
			lagos := time.FixedZone("WAT", 3600)
			return first(fw.Events(ctx, FirewallEventQuery{From: time.Date(2026, 12, 1, 1, 0, 0, 0, lagos), To: time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC), Limit: 5}))
		}, "GET " + s + "/web/firewall/events?from=2026-12-01T00%3A00%3A00Z&limit=5&to=2026-12-02T00%3A00%3A00Z", ""},

		{"sign-in get", `{}`, func() error { return first(in.Get(ctx)) }, "GET " + s + "/web/ingress/port1/sign-in", ""},
		{"sign-in members", `{}`, func() error {
			return first(in.Update(ctx, UpdateSignInInput{SignInSettings: SignInSettings{Mode: SignInModeMembers}}))
		}, "PUT " + s + "/web/ingress/port1/sign-in", `{"mode":"members"}`},
		{"sign-in oidc", `{}`, func() error {
			return first(in.Update(ctx, UpdateSignInInput{SignInSettings: SignInSettings{IssuerURL: "https://id.example.com", ClientID: "c", AllowAnyUser: true}, ClientSecret: "x"}))
		}, "PUT " + s + "/web/ingress/port1/sign-in", `{"issuer_url":"https://id.example.com","client_id":"c","allow_any_user":true,"client_secret":"x"}`},
		{"sign-in disable", ``, func() error { return in.Disable(ctx) }, "DELETE " + s + "/web/ingress/port1/sign-in", ""},
		{"sign-in sign out all", ``, func() error { return in.SignOutAll(ctx) }, "POST " + s + "/web/ingress/port1/sign-in/sign-out-all", ""},
		{"sign-in test", ``, func() error { return in.TestConnection(ctx, "https://id.example.com") }, "POST " + s + "/web/ingress/port1/sign-in/test-connection", `{"issuer_url":"https://id.example.com"}`},
		{"sign-in events", `{}`, func() error {
			return first(in.Events(ctx, SignInEventQuery{Email: "a+b@example.com", Outcome: SignInOutcomeRefused, Limit: 10, Cursor: "n"}))
		}, "GET " + s + "/web/ingress/port1/sign-in/events?cursor=n&email=a%2Bb%40example.com&limit=10&outcome=refused", ""},
		{"site sign-in", `{}`, func() error { return first(site.SignIn().Get(ctx)) }, "GET " + s + "/site/site/sign-in", ""},

		{"zone import", `{"import":{}}`, func() error { return first(dns.ImportZoneFile(ctx, "z", "@ A 1.2.3.4", true)) },
			"POST /v1/workspaces/ws/dns/zones/z/import", `{"zone_file":"@ A 1.2.3.4","dry_run":true}`},
		{"policies", `{"policies":[]}`, func() error { return first(dns.TrafficPolicies(ctx, "z")) }, "GET /v1/workspaces/ws/dns/zones/z/policies", ""},
		{"policy create", `{"policy":{}}`, func() error { return first(dns.CreateTrafficPolicy(ctx, "z", testPolicy)) }, "POST /v1/workspaces/ws/dns/zones/z/policies", testPolicyJSON},
		{"policy update", `{"policy":{}}`, func() error { return first(dns.UpdateTrafficPolicy(ctx, "z", "y", testPolicy)) }, "PUT /v1/workspaces/ws/dns/zones/z/policies/y", testPolicyJSON},
		{"policy delete", ``, func() error { return dns.DeleteTrafficPolicy(ctx, "z", "y") }, "DELETE /v1/workspaces/ws/dns/zones/z/policies/y", ""},
		{"networks", `{"networks":[]}`, func() error { return first(dns.Networks(ctx)) }, "GET /v1/workspaces/ws/dns/networks", ""},

		{"domain zerodata off", `{}`, func() error { return first(services.SetDomainZeroData(ctx, "web", "a.com", false)) }, "PUT " + s + "/web/domains/zerodata", `{"domain":"a.com","enabled":false}`},
		{"domain txt", `{}`, func() error { return first(services.RequestCertificateTXT(ctx, "web", "a.com")) }, "POST " + s + "/web/domains/acme-txt", `{"domain":"a.com"}`},
		{"gpus none", `{}`, func() error { return first(services.SetGPUs(ctx, "web", 0)) }, "PATCH " + s + "/web", `{"action":"gpus","gpus":0}`},
		{"desktop token", `{}`, func() error { return first(services.CreateDesktopToken(ctx, "vm", DesktopControl)) }, "POST " + s + "/vm/desktop/tokens", `{"mode":"control"}`},

		{"site delivery", `{}`, func() error { return first(site.SetDelivery(ctx, UpdateDeliveryInput{HTTP2Enabled: ptr(false)})) }, "PUT " + s + "/site/site/performance", `{"http2_enabled":false}`},
		{"bucket delivery", `{}`, func() error {
			return first(services.Bucket("b").SetDelivery(ctx, UpdateDeliveryInput{CompressionEnabled: ptr(true)}))
		}, "PUT " + s + "/b/s3/performance", `{"compression_enabled":true}`},
		{"redirect", `{}`, func() error { return first(site.SetDomainRedirect(ctx, "www.a.com", "a.com")) }, "PATCH " + s + "/site/site/domains/www.a.com", `{"redirect_to":"a.com"}`},
		{"redirect cleared", `{}`, func() error { return first(site.SetDomainRedirect(ctx, "www.a.com", "")) }, "PATCH " + s + "/site/site/domains/www.a.com", `{"redirect_to":""}`},
		{"upload key", `{}`, func() error { return first(site.UploadCredentials(ctx)) }, "POST " + s + "/site/site/upload-credentials/reveal", ""},
		{"upload key again", `{}`, func() error { return first(site.RegenerateUploadCredentials(ctx)) }, "POST " + s + "/site/site/upload-credentials/regenerate", ""},

		{"calls key", `{}`, func() error { return first(calls.Credentials(ctx)) }, "POST " + s + "/rtc/calls/credentials/reveal", ""},
		{"calls rotate", `{}`, func() error { return first(calls.RotateKey(ctx)) }, "POST " + s + "/rtc/calls/key/rotate", ""},
		{"calls usage", `{"days":[]}`, func() error { return first(calls.Usage(ctx)) }, "GET " + s + "/rtc/calls/usage", ""},

		{"github repositories", `{}`, func() error { return first(gh.Repositories(ctx)) }, "GET " + e + "/github-deployments/repositories", ""},
		{"github connect", `{}`, func() error { return first(gh.Connect(ctx)) }, "POST " + e + "/github-deployments/connect", ""},
		{"github detect", `{}`, func() error {
			return first(gh.Detect(ctx, GitHubRepository{ID: 1, Installation: 2}.Select("main", "web")))
		}, "POST " + e + "/github-deployments/detect", `{"repository_id":1,"installation":2,"branch":"main","directory":"web"}`},
		{"laravel deploy", `{"id":"b"}`, func() error {
			return first(gh.DeployLaravel(ctx, DeployLaravelInput{GitHubSelection: GitHubSelection{RepositoryID: 1, Installation: 2}, Name: "shop", PHPVersion: "8.4", Database: ServiceTypePostgres, Worker: true}))
		}, "POST " + e + "/github-deployments/import", `{"repository_id":1,"installation":2,"name":"shop","php_version":"8.4","database":"postgres","worker":true,"scheduler":false,"migrations":false,"redis":false,"bucket":false,"email":false}`},
		{"builds", `[]`, func() error { return first(gh.Builds(ctx)) }, "GET " + e + "/github-deployments", ""},
		{"build logs", `{}`, func() error { return first(gh.BuildLogs(ctx, "b")) }, "GET " + e + "/github-deployments/b/logs", ""},
		{"build retry", `{"id":"b"}`, func() error { return gh.RetryBuild(ctx, "b") }, "POST " + e + "/github-deployments/b/retry", ""},
		{"build price", `{}`, func() error { return first(gh.BuildPrice(ctx)) }, "GET " + e + "/github-deployments/build-pricing", ""},
		{"site source", `{"source":null}`, func() error { return first(gh.StaticSiteSource(ctx, "site")) }, "GET " + e + "/github-deployments/static-sites/site/source", ""},
		{"site connect, variables kept", `{"id":"b"}`, func() error {
			return first(gh.ConnectStaticSiteSource(ctx, "site", ConnectStaticSiteSourceInput{GitHubSelection: GitHubSelection{RepositoryID: 1, Installation: 2}, OutputDirectory: "dist"}))
		}, "POST " + e + "/github-deployments/static-sites/site/source", `{"repository_id":1,"installation":2,"output_directory":"dist","preview_branches":false}`},
		{"site connect, variables cleared", `{"id":"b"}`, func() error {
			return first(gh.ConnectStaticSiteSource(ctx, "site", ConnectStaticSiteSourceInput{OutputDirectory: "dist", Variables: &map[string]string{}}))
		}, "POST " + e + "/github-deployments/static-sites/site/source", `{"repository_id":0,"installation":0,"output_directory":"dist","preview_branches":false,"variables":{}}`},
		{"site disconnect", ``, func() error { return gh.DisconnectStaticSiteSource(ctx, "site") }, "DELETE " + e + "/github-deployments/static-sites/site/source", ""},
		{"site builds", `[]`, func() error { return first(gh.StaticSiteBuilds(ctx, "site")) }, "GET " + e + "/github-deployments/static-sites/site/builds", ""},
		{"site build logs", `{}`, func() error { return first(gh.StaticSiteBuildLogs(ctx, "site", "b")) }, "GET " + e + "/github-deployments/static-sites/site/builds/b/logs", ""},
		{"site build retry", `{"id":"b"}`, func() error { return gh.RetryStaticSiteBuild(ctx, "site", "b") }, "POST " + e + "/github-deployments/static-sites/site/builds/b/retry", ""},

		{"notifications", `{}`, func() error { return first(notify.Get(ctx)) }, "GET /v1/workspaces/ws/notifications", ""},
		{"notifications update", ``, func() error {
			return notify.Update(ctx, UpdateNotificationsInput{EmailEnabled: true, DefaultLevel: NotifyFailures})
		}, "PUT /v1/workspaces/ws/notifications", `{"email_enabled":true,"townsquare_enabled":false,"default_level":"failures"}`},
		{"notifications service default", ``, func() error { return notify.SetServiceLevel(ctx, "web", NotifyDefault) }, "PUT /v1/workspaces/ws/notifications/services/web", `{"level":""}`},
		{"notifications townsquare", `{}`, func() error { return first(notify.ConnectTownsquare(ctx)) }, "POST /v1/workspaces/ws/notifications/townsquare", ""},

		{"tokens", `{"tokens":[]}`, func() error { return first(ws.Tokens().List(ctx)) }, "GET /v1/workspaces/ws/tokens", ""},
		{"token, every scope", `{"token":{}}`, func() error { return first(ws.Tokens().Create(ctx, "ci")) }, "POST /v1/workspaces/ws/tokens", `{"name":"ci"}`},
		{"token, one scope", `{"token":{}}`, func() error { return first(ws.Tokens().Create(ctx, "ci", WorkspaceTokenScopeDNS)) }, "POST /v1/workspaces/ws/tokens", `{"name":"ci","scopes":["dns"]}`},
		{"token delete", ``, func() error { return ws.Tokens().Delete(ctx, "t") }, "DELETE /v1/workspaces/ws/tokens/t", ""},
		{"balance", `{}`, func() error { return first(ws.Balance(ctx)) }, "GET /v1/workspaces/ws/balance", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec.reply = tc.reply
			if err := tc.call(); err != nil {
				t.Fatal(err)
			}
			if got := rec.method + " " + rec.path; got != tc.want {
				t.Errorf("request = %s\nwant      %s", got, tc.want)
			}
			if rec.body != tc.body {
				t.Errorf("body = %s\nwant   %s", rec.body, tc.body)
			}
		})
	}
}

var testPolicy = DNSTrafficPolicyInput{Name: "app", DNSTrafficPolicySpec: DNSTrafficPolicySpec{
	Pools:       []DNSPolicyPool{{Name: "zero", Targets: []DNSPolicyTarget{{Address: "203.0.113.1"}}}},
	Rules:       []DNSPolicyRule{{Networks: []string{"mtn-ng"}, Pool: "zero"}},
	HealthCheck: &DNSHealthCheck{Protocol: "https"},
}}

const testPolicyJSON = `{"name":"app","pools":[{"name":"zero","targets":[{"address":"203.0.113.1"}]}],"rules":[{"networks":["mtn-ng"],"pool":"zero"}],"health_check":{"protocol":"https"}}`

func TestFirewallRuleUpdate(t *testing.T) {
	ctx := context.Background()
	rec, client := newRecorder(t)
	fw := client.Workspace("ws").Project("p").Env("prod").Services().Firewall("web")

	if _, err := fw.UpdateRule(ctx, "id", FirewallRuleInput{Name: "r", Action: FirewallBlock}); err == nil || rec.method != "" {
		t.Fatalf("a rule update without a priority was sent: %v", err)
	}

	// A rule read back and sent again with one change keeps everything else.
	rec.reply = `{"rules":[{"id":"r1","name":"login","priority":30,"action":"block","enabled":false,
		"match":{"path_prefixes":["/login"],"asns":[29465],"headers":[{"name":"x-a","op":"absent"}]},
		"rate_limit":{"requests":10,"period_seconds":60}}]}`
	got, err := fw.Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	in := got.Rules[0].Input()
	in.Name = "sign in"
	if _, err := fw.UpdateRule(ctx, got.Rules[0].ID, in); err != nil {
		t.Fatal(err)
	}
	want := `{"name":"sign in","priority":30,"action":"block","enabled":false,"match":{"asns":[29465],"path_prefixes":["/login"],"headers":[{"name":"x-a","op":"absent"}]},"rate_limit":{"requests":10,"period_seconds":60}}`
	if rec.body != want {
		t.Fatalf("body = %s\nwant   %s", rec.body, want)
	}
}

func TestGitHubConnectionRepositories(t *testing.T) {
	ctx := context.Background()
	rec, client := newRecorder(t)
	gh := client.Workspace("ws").Project("p").Env("prod").GitHub()

	rec.status, rec.reply = http.StatusAccepted, `{"pending":true}`
	if _, err := gh.ConnectionRepositories(ctx, "c"); !errors.Is(err, ErrGitHubConnectionPending) {
		t.Fatalf("pending: %v", err)
	}
	rec.status, rec.reply = http.StatusOK, `[{"id":7,"installation":9,"full_name":"a/b","default_branch":"main","private":true}]`
	repos, err := gh.ConnectionRepositories(ctx, "c")
	if err != nil || len(repos) != 1 || repos[0].FullName != "a/b" || repos[0].Installation != 9 {
		t.Fatalf("repos = %+v, %v", repos, err)
	}
	if rec.path != "/v1/workspaces/ws/projects/p/envs/prod/github-deployments/connections/c/repositories" {
		t.Fatalf("path = %s", rec.path)
	}
	rec.reply = `[]`
	if repos, err := gh.ConnectionRepositories(ctx, "c"); err != nil || len(repos) != 0 {
		t.Fatalf("no repositories = %+v, %v", repos, err)
	}
	rec.status, rec.reply = http.StatusForbidden, `{"message":"no"}`
	if _, err := gh.ConnectionRepositories(ctx, "c"); !IsForbidden(err) {
		t.Fatalf("refused: %v", err)
	}
}

func TestNewResponses(t *testing.T) {
	ctx := context.Background()
	rec, client := newRecorder(t)
	ws := client.Workspace("ws")
	env := ws.Project("p").Env("prod")
	services := env.Services()

	rec.reply = `{"mode":"oidc","issuer_url":"https://id","enabled":true,"protection_status":"pending","redirect_uris":["https://a/cb"]}`
	if in, err := services.SignIn("web", "p1").Get(ctx); err != nil || in.IssuerURL != "https://id" || !in.Enabled || in.ProtectionStatus != SignInPending || len(in.RedirectURIs) != 1 {
		t.Errorf("sign-in = %+v, %v", in, err)
	}
	rec.reply = `{"policies":[{"slug":"s","name":"app","ttl":60,"pools":[{"name":"a","targets":[{"address":"203.0.113.1","weight":5}]}],"default_pool":"a"}]}`
	if p, err := ws.DNS().TrafficPolicies(ctx, "z"); err != nil || len(p) != 1 || p[0].Pools[0].Targets[0].Weight != 5 || p[0].DefaultPool != "a" {
		t.Errorf("policies = %+v, %v", p, err)
	}
	rec.reply = `{"hostname":"a.com","status":"verified","edge":{"name":"x.edge","zerodata":true,"state":"switching"},"acme":{"record_name":"_acme-challenge.a.com","https":"ready_to_switch","txt":{"record_value":"v","until":"2026-12-23T00:00:00Z"}}}`
	if v, err := services.CheckDomainVerification(ctx, "web", "a.com"); err != nil || v.Edge == nil || !v.Edge.ZeroData || v.ACME.HTTPS != DomainHTTPSReadyToSwitch || v.ACME.TXT.RecordValue != "v" {
		t.Errorf("verification = %+v, %v", v, err)
	}
	rec.reply = `{"token":{"slug":"t","key":"sk_ws_x","last_used_at":null,"created_by":{"name":"Ada"}}}`
	if tok, err := ws.Tokens().Create(ctx, "ci"); err != nil || tok.Key != "sk_ws_x" || tok.LastUsedAt != nil || tok.CreatedBy.Name != "Ada" {
		t.Errorf("token = %+v, %v", tok, err)
	}
	rec.reply = `{"source":null}`
	if src, err := env.GitHub().StaticSiteSource(ctx, "site"); err != nil || src != nil {
		t.Errorf("unconnected source = %+v, %v", src, err)
	}
	rec.reply = `{"id":"b1"}`
	if id, err := env.GitHub().DeployLaravel(ctx, DeployLaravelInput{}); err != nil || id != "b1" {
		t.Errorf("build = %q, %v", id, err)
	}
	rec.reply = `{"slug":"web","type":"docker","gpus":1}`
	if svc, err := services.SetGPUs(ctx, "web", 1); err != nil || svc.GPUs != 1 {
		t.Errorf("service = %+v, %v", svc, err)
	}

	// Leaving GPUs out of any other update keeps the service's.
	b, _ := json.Marshal(UpdateServiceInput{Action: "name", Name: "x"})
	if strings.Contains(string(b), "gpus") {
		t.Errorf("gpus sent with another action: %s", b)
	}
}

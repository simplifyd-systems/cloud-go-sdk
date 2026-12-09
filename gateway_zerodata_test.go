package cloud

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Add and Update get the stored route back, with the external server in
// external_host and external_tls; the SDK hands back external_url as the
// service read does.
func TestGatewayRoutesExternalURL(t *testing.T) {
	var bodies []map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in map[string]any
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &in)
		bodies = append(bodies, in)
		switch r.Method + " " + r.URL.Path {
		case "POST /v1/workspaces/ws/projects/p/envs/prod/svcs/gw/gateway-routes":
			_, _ = io.WriteString(w, `{"id": 7, "slug": "r1", "path_prefix": "/api", "backend_slug": "", "backend_port": 8443,
				"external_host": "api.example.com", "external_tls": true, "strip_prefix": false, "priority": 0}`)
		case "PUT /v1/workspaces/ws/projects/p/envs/prod/svcs/gw/gateway-routes/r1":
			_, _ = io.WriteString(w, `{"id": 7, "slug": "r1", "path_prefix": "/api", "backend_slug": "", "backend_port": 80,
				"external_host": "2001:db8::1", "external_tls": false}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	routes := NewClient(WithBaseURL(server.URL)).Workspace("ws").Project("p").Env("prod").Services().GatewayRoutes("gw")
	route, err := routes.Add(context.Background(), GatewayRouteInput{PathPrefix: "/api", ExternalURL: "https://api.example.com:8443"})
	if err != nil {
		t.Fatal(err)
	}
	if route.ExternalURL != "https://api.example.com:8443" || route.BackendSlug != "" || route.Slug != "r1" {
		t.Errorf("added route = %+v", route)
	}
	if _, ok := bodies[0]["backend_slug"]; ok {
		t.Errorf("an external route should not send backend_slug: %v", bodies[0])
	}
	if bodies[0]["external_url"] != "https://api.example.com:8443" {
		t.Errorf("body = %v", bodies[0])
	}

	route, err = routes.Update(context.Background(), "r1", GatewayRouteInput{PathPrefix: "/api", ExternalURL: "http://[2001:db8::1]"})
	if err != nil {
		t.Fatal(err)
	}
	if route.ExternalURL != "http://[2001:db8::1]" {
		t.Errorf("updated route external_url = %q", route.ExternalURL)
	}
}

func TestGatewayRouteReadBack(t *testing.T) {
	var svc Service
	body := `{"type": "http_gateway", "http_gateway_svc": {"routes": [
		{"slug": "r1", "path_prefix": "/api", "backend_slug": "", "backend_port": 443,
		 "external_url": "https://api.example.com", "blocked": "unresolved"},
		{"slug": "r2", "path_prefix": "/", "backend_slug": "web", "backend_port": 8080, "backend_type": "docker"}]}}`
	if err := json.Unmarshal([]byte(body), &svc); err != nil {
		t.Fatal(err)
	}
	if svc.HTTPGateway == nil || len(svc.HTTPGateway.Routes) != 2 {
		t.Fatalf("gateway = %+v", svc.HTTPGateway)
	}
	if r := svc.HTTPGateway.Routes[0]; r.ExternalURL != "https://api.example.com" || r.Blocked != GatewayRouteBlockedUnresolved {
		t.Errorf("external route = %+v", r)
	}
}

func TestServiceZeroData(t *testing.T) {
	var calls []string
	var lastBody string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		b, _ := io.ReadAll(r.Body)
		lastBody = string(b)
		_, _ = io.WriteString(w, `{"enabled": true, "domains": [{"hostname": "app.example.com", "zerodata": true}], "headers": true}`)
	}))
	defer server.Close()

	svcs := NewClient(WithBaseURL(server.URL)).Workspace("ws").Project("p").Env("prod").Services()
	ctx := context.Background()
	v, err := svcs.ZeroData(ctx, "gw")
	if err != nil {
		t.Fatal(err)
	}
	if !v.Enabled || v.Headers == nil || !*v.Headers || len(v.Domains) != 1 || v.Domains[0].Hostname != "app.example.com" {
		t.Errorf("zerodata = %+v", v)
	}
	if _, err := svcs.SetZeroData(ctx, "gw", false); err != nil {
		t.Fatal(err)
	}
	if lastBody != `{"enabled":false}` {
		t.Errorf("SetZeroData body = %s; false must be sent, not left out", lastBody)
	}
	if _, err := svcs.SetZeroDataHeaders(ctx, "gw", true); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"GET /v1/workspaces/ws/projects/p/envs/prod/svcs/gw/zerodata",
		"PUT /v1/workspaces/ws/projects/p/envs/prod/svcs/gw/zerodata",
		"PUT /v1/workspaces/ws/projects/p/envs/prod/svcs/gw/zerodata/headers",
	}
	for i := range want {
		if i >= len(calls) || calls[i] != want[i] {
			t.Fatalf("calls = %v, want %v", calls, want)
		}
	}
}

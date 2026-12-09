package cloud

import (
	"context"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestZeroDataKeysAndUsage(t *testing.T) {
	var seen []string
	var bodies []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.RequestURI())
		b, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(b))
		switch r.Method + " " + r.URL.Path {
		case "GET /v1/workspaces/ws/projects/p/envs/prod/svcs/gw/zerodata/keys":
			_, _ = io.WriteString(w, `{"keys": [{"kid": "zdk_a", "name": "prod", "alg": "EdDSA", "public_key": "abc", "created_at": "2026-12-09T10:00:00Z"}]}`)
		case "POST /v1/workspaces/ws/projects/p/envs/prod/svcs/gw/zerodata/keys":
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"kid": "zdk_b", "name": "prod", "alg": "EdDSA", "public_key": "abc", "private_key": "-----BEGIN PRIVATE KEY-----"}`)
		case "DELETE /v1/workspaces/ws/projects/p/envs/prod/svcs/gw/zerodata/keys/zdk_b":
			_, _ = io.WriteString(w, `{"success": true}`)
		case "GET /v1/workspaces/ws/projects/p/envs/prod/svcs/gw/zerodata/users":
			_, _ = io.WriteString(w, `{"from": "2026-12-01", "to": "2026-12-09", "total": 3, "users": [{"user_ref": "u1", "zero_rated_bytes": 10}]}`)
		case "GET /v1/workspaces/ws/projects/p/envs/prod/svcs/gw/zerodata/usage":
			_, _ = io.WriteString(w, `{"user_ref": "u/1", "days": [{"day": "2026-12-09", "carriers": [{"carrier": "mtn_nigeria", "zero_rated": true, "bytes_out": 5}]}]}`)
		case "POST /v1/workspaces/ws/projects/p/envs/prod/svcs/gw/gateway-routes":
			_, _ = io.WriteString(w, `{"slug": "r1", "path_prefix": "/", "zerodata_token": "required"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	ctx := context.Background()
	client := NewClient(WithBaseURL(server.URL))
	services := client.Workspace("ws").Project("p").Env("prod").Services()
	keys := services.ZeroDataKeys("gw")

	list, err := keys.List(ctx)
	if err != nil || len(list) != 1 || list[0].Kid != "zdk_a" || list[0].Algorithm != "EdDSA" {
		t.Fatalf("list = %+v, %v", list, err)
	}
	key, err := keys.Create(ctx, "prod")
	if err != nil || key.Kid != "zdk_b" || key.PrivateKey == "" {
		t.Fatalf("create = %+v, %v", key, err)
	}
	if err := keys.Revoke(ctx, "zdk_b"); err != nil {
		t.Fatal(err)
	}

	users, err := services.ZeroDataUsers(ctx, "gw", ZeroDataUsageRange{From: "2026-12-01", To: "2026-12-09"}, 10)
	if err != nil || users.Total != 3 || users.Users[0].UserRef != "u1" {
		t.Fatalf("users = %+v, %v", users, err)
	}
	if _, err := services.ZeroDataUsers(ctx, "gw", ZeroDataUsageRange{}, 0); err != nil {
		t.Fatal(err)
	}
	usage, err := services.ZeroDataUserUsage(ctx, "gw", "u/1", ZeroDataUsageRange{})
	if err != nil || usage.Days[0].Carriers[0].BytesOut != 5 {
		t.Fatalf("usage = %+v, %v", usage, err)
	}
	if _, err := services.ZeroDataUserUsage(ctx, "gw", "", ZeroDataUsageRange{}); err == nil {
		t.Fatal("usage without a user")
	}
	route, err := services.GatewayRoutes("gw").Add(ctx, GatewayRouteInput{PathPrefix: "/", BackendSlug: "api", BackendPort: 80, ZeroDataToken: ZeroDataTokenRequired})
	if err != nil || route.ZeroDataToken != ZeroDataTokenRequired {
		t.Fatalf("route = %+v, %v", route, err)
	}

	want := []string{
		"GET /v1/workspaces/ws/projects/p/envs/prod/svcs/gw/zerodata/keys",
		"POST /v1/workspaces/ws/projects/p/envs/prod/svcs/gw/zerodata/keys",
		"DELETE /v1/workspaces/ws/projects/p/envs/prod/svcs/gw/zerodata/keys/zdk_b",
		"GET /v1/workspaces/ws/projects/p/envs/prod/svcs/gw/zerodata/users?from=2026-12-01&limit=10&to=2026-12-09",
		"GET /v1/workspaces/ws/projects/p/envs/prod/svcs/gw/zerodata/users",
		"GET /v1/workspaces/ws/projects/p/envs/prod/svcs/gw/zerodata/usage?user_ref=u%2F1",
		"POST /v1/workspaces/ws/projects/p/envs/prod/svcs/gw/gateway-routes",
	}
	if strings.Join(seen, "\n") != strings.Join(want, "\n") {
		t.Fatalf("requests:\n%s", strings.Join(seen, "\n"))
	}
	if bodies[1] != `{"name":"prod"}` || !strings.Contains(bodies[6], `"zerodata_token":"required"`) {
		t.Fatalf("bodies = %q", bodies)
	}
	// A route update that leaves the setting out doesn't send it, so the
	// route keeps its setting.
	b, _ := json.Marshal(GatewayRouteInput{PathPrefix: "/"})
	if strings.Contains(string(b), "zerodata_token") {
		t.Fatalf("empty setting sent: %s", b)
	}
}

func TestZeroDataTokenSigner(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(nil)
	der, _ := x509.MarshalPKCS8PrivateKey(priv)
	pemKey := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})

	signer, err := NewZeroDataTokenSigner("zdk_a", pemKey)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_800_000_000, 0)
	signer.now = func() time.Time { return now }
	token, err := signer.Sign("user-42", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		t.Fatalf("token = %q", token)
	}
	sig, _ := base64.RawURLEncoding.DecodeString(parts[2])
	if !ed25519.Verify(pub, []byte(parts[0]+"."+parts[1]), sig) {
		t.Fatal("signature doesn't verify")
	}
	var header map[string]string
	var claims map[string]any
	h, _ := base64.RawURLEncoding.DecodeString(parts[0])
	c, _ := base64.RawURLEncoding.DecodeString(parts[1])
	_ = json.Unmarshal(h, &header)
	_ = json.Unmarshal(c, &claims)
	if header["alg"] != "EdDSA" || header["kid"] != "zdk_a" {
		t.Fatalf("header = %v", header)
	}
	if _, hasGw := claims["gw"]; hasGw || claims["sub"] != "user-42" || claims["iat"] != float64(1_800_000_000) || claims["exp"] != float64(1_800_003_600) {
		t.Fatalf("claims = %v", claims)
	}

	for _, bad := range []struct {
		sub string
		ttl time.Duration
	}{
		{"", time.Hour},
		{strings.Repeat("u", 129), time.Hour},
		{"u", 0},
		{"u", 25 * time.Hour},
	} {
		if _, err := signer.Sign(bad.sub, bad.ttl); err == nil {
			t.Errorf("signed %+v", bad)
		}
	}
	if _, err := NewZeroDataTokenSigner("zdk_a", []byte("not a key")); err == nil {
		t.Error("read a bad key")
	}
	if _, err := NewZeroDataTokenSigner("", pemKey); err == nil {
		t.Error("no key ID")
	}
}

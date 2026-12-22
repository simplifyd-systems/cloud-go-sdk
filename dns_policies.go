package cloud

import (
	"context"
	"fmt"
	"time"
)

// Traffic policies answer DNS queries for a name differently depending on who
// asks: by mobile network, ASN, country or continent, with an optional health
// check that moves traffic off failing servers. A name with a policy can't also
// have A, AAAA, CNAME or ALIAS records. A workspace's first policy is free, up
// to 4 addresses; past that, policies are charged for.

// DNSTrafficPolicy is a traffic policy in a zone.
type DNSTrafficPolicy struct {
	Slug string `json:"slug"`
	// Name is relative to the zone: "@", "app", "*.api".
	Name string `json:"name"`
	TTL  uint32 `json:"ttl"`
	DNSTrafficPolicySpec
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// DNSTrafficPolicyInput creates or replaces a traffic policy.
type DNSTrafficPolicyInput struct {
	// Name is relative ("app"), or "@" for the domain itself.
	Name string `json:"name"`
	// TTL is in seconds; 60 when zero, so that failover is quick.
	TTL uint32 `json:"ttl,omitempty"`
	DNSTrafficPolicySpec
}

// DNSTrafficPolicySpec is what a policy does.
type DNSTrafficPolicySpec struct {
	// Pools are the places traffic can go, in failover order.
	Pools []DNSPolicyPool `json:"pools"`
	// Rules pick a pool. The first that matches the asker wins.
	Rules []DNSPolicyRule `json:"rules,omitempty"`
	// DefaultPool answers whoever no rule matches; the first pool when empty.
	DefaultPool string `json:"default_pool,omitempty"`
	// HealthCheck takes a target out of answers while it fails, and moves a
	// pool's traffic to the next pool when all of its targets do.
	HealthCheck *DNSHealthCheck `json:"health_check,omitempty"`
}

// DNSPolicyPool is a named group of servers.
type DNSPolicyPool struct {
	Name    string            `json:"name"`
	Targets []DNSPolicyTarget `json:"targets"`
}

// DNSPolicyTarget is one server in a pool.
type DNSPolicyTarget struct {
	// Address is a public IPv4 or IPv6 address.
	Address string `json:"address"`
	// Weight is the target's share of its pool, 1 to 100. When a pool's
	// healthy targets all weigh the same, they are all returned; otherwise
	// one is picked, in proportion to weight.
	Weight uint8 `json:"weight,omitempty"`
}

// DNSPolicyRule sends askers matching anything it lists to a pool.
type DNSPolicyRule struct {
	// Networks are DNSNetwork IDs, such as "mtn-ng". See DNSClient.Networks.
	Networks []string `json:"networks,omitempty"`
	ASNs     []uint32 `json:"asns,omitempty"`
	// Countries are ISO 3166-1 alpha-2 codes, such as "NG".
	Countries []string `json:"countries,omitempty"`
	// Continents are AF, AN, AS, EU, NA, OC or SA.
	Continents []string `json:"continents,omitempty"`
	Pool       string   `json:"pool"`
}

// DNSNetwork is a mobile network a policy rule can name.
type DNSNetwork struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Country string   `json:"country"`
	ASNs    []uint32 `json:"asns"`
}

func (d *DNSClient) policies(zoneSlug string) string {
	return d.zones() + "/" + zoneSlug + "/policies"
}

// TrafficPolicies lists a zone's traffic policies.
func (d *DNSClient) TrafficPolicies(ctx context.Context, zoneSlug string) ([]DNSTrafficPolicy, error) {
	var out struct {
		Policies []DNSTrafficPolicy `json:"policies"`
	}
	if err := d.client.get(ctx, d.policies(zoneSlug), &out); err != nil {
		return nil, err
	}
	return out.Policies, nil
}

// CreateTrafficPolicy adds a traffic policy to a zone, which can have at most
// 25.
func (d *DNSClient) CreateTrafficPolicy(ctx context.Context, zoneSlug string, input DNSTrafficPolicyInput) (*DNSTrafficPolicy, error) {
	var out struct {
		Policy DNSTrafficPolicy `json:"policy"`
	}
	if err := d.client.post(ctx, d.policies(zoneSlug), input, &out); err != nil {
		return nil, err
	}
	return &out.Policy, nil
}

// UpdateTrafficPolicy replaces a traffic policy: every field is set from
// input.
func (d *DNSClient) UpdateTrafficPolicy(ctx context.Context, zoneSlug, policySlug string, input DNSTrafficPolicyInput) (*DNSTrafficPolicy, error) {
	var out struct {
		Policy DNSTrafficPolicy `json:"policy"`
	}
	if err := d.client.put(ctx, d.policies(zoneSlug)+"/"+policySlug, input, &out); err != nil {
		return nil, err
	}
	return &out.Policy, nil
}

// DeleteTrafficPolicy removes a traffic policy from a zone. Its name stops
// answering until it has records of its own.
func (d *DNSClient) DeleteTrafficPolicy(ctx context.Context, zoneSlug, policySlug string) error {
	return d.client.delete(ctx, d.policies(zoneSlug)+"/"+policySlug, nil)
}

// Networks lists the mobile networks a traffic policy rule can name.
func (d *DNSClient) Networks(ctx context.Context) ([]DNSNetwork, error) {
	var out struct {
		Networks []DNSNetwork `json:"networks"`
	}
	if err := d.client.get(ctx, fmt.Sprintf("/v1/workspaces/%s/dns/networks", d.ws), &out); err != nil {
		return nil, err
	}
	return out.Networks, nil
}

// DNSHealthCheck is how a policy tells whether a target is up: a request that
// must be answered with a 200.
type DNSHealthCheck struct {
	// Protocol is "http" or "https".
	Protocol string `json:"protocol"`
	// Port is 80 for http and 443 for https when zero.
	Port uint16 `json:"port,omitempty"`
	// Path is "/" when empty.
	Path string `json:"path,omitempty"`
	// Host is sent as the Host header and, over https, the TLS server name.
	// It is the policy's own name when empty.
	Host string `json:"host,omitempty"`
	// Expect, when set, must appear in the response body.
	Expect string `json:"expect,omitempty"`
}

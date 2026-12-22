package cloud

import (
	"context"
	"errors"
	"net/url"
	"strconv"
	"time"
)

// A service's edge firewall checks every request to its hostnames before the
// request reaches it. Docker services, HTTP gateways and static sites can have
// one.
//
// Rules are checked in ascending priority. The first allow or block rule that
// matches decides; a log rule records the request and checking goes on. With no
// such match the firewall's DefaultAction decides. Managed rules, the OWASP
// Core Rule Set, run after the service's own; an allow rule skips them.
//
// Changes to rules apply within seconds, without a deploy.

// FirewallMode is whether a firewall acts on its decisions or only records
// them.
type FirewallMode string

const (
	// FirewallModeLog blocks nothing: what would have been blocked is
	// recorded as an event with Enforced false.
	FirewallModeLog     FirewallMode = "log"
	FirewallModeEnforce FirewallMode = "enforce"
)

// FirewallAction is what a rule does with a request it matches.
type FirewallAction string

const (
	FirewallAllow FirewallAction = "allow"
	FirewallBlock FirewallAction = "block"
	FirewallLog   FirewallAction = "log"
)

// FirewallManagedMode is what a firewall's managed rules do.
type FirewallManagedMode string

const (
	FirewallManagedOff   FirewallManagedMode = "off"
	FirewallManagedLog   FirewallManagedMode = "log"
	FirewallManagedBlock FirewallManagedMode = "block"
)

// FirewallHeaderOp is how a header condition compares.
type FirewallHeaderOp string

const (
	FirewallHeaderPresent  FirewallHeaderOp = "present"
	FirewallHeaderAbsent   FirewallHeaderOp = "absent"
	FirewallHeaderEquals   FirewallHeaderOp = "equals"
	FirewallHeaderContains FirewallHeaderOp = "contains"
)

// ServiceFirewall is a service's firewall with its rules.
type ServiceFirewall struct {
	Enabled       bool                 `json:"enabled"`
	Mode          FirewallMode         `json:"mode"`
	DefaultAction FirewallAction       `json:"default_action"`
	ManagedRules  FirewallManagedRules `json:"managed_rules"`
	// Hostnames are the hostnames the firewall covers once enabled.
	Hostnames []string       `json:"hostnames"`
	Rules     []FirewallRule `json:"rules"`
	UpdatedAt *time.Time     `json:"updated_at,omitempty"`
}

// FirewallManagedRules is a firewall's managed rules setting. Each managed
// rule a request matches adds to its score, and one scoring AnomalyThreshold
// or more is flagged.
type FirewallManagedRules struct {
	Mode FirewallManagedMode `json:"mode"`
	// ParanoiaLevel is 1 to 4: a higher level runs more rules, and flags more
	// legitimate traffic.
	ParanoiaLevel int32 `json:"paranoia_level"`
	// AnomalyThreshold is 1 to 1000.
	AnomalyThreshold int32 `json:"anomaly_threshold"`
	// InspectBody has request bodies checked too, up to their first 8 KiB.
	InspectBody bool                       `json:"inspect_body"`
	Exclusions  []FirewallManagedExclusion `json:"exclusions"`
	// RuleSet names the rules and their version.
	RuleSet string `json:"rule_set"`
}

// FirewallManagedExclusion switches managed rules off for legitimate requests
// they flag. No RuleIDs means every managed rule, and no PathPrefixes every
// path; one of the two is required.
type FirewallManagedExclusion struct {
	RuleIDs      []int    `json:"rule_ids,omitempty"`
	PathPrefixes []string `json:"path_prefixes,omitempty"`
}

// FirewallRule is one of a firewall's rules.
type FirewallRule struct {
	ID        string             `json:"id"`
	Name      string             `json:"name"`
	Priority  int32              `json:"priority"`
	Action    FirewallAction     `json:"action"`
	Enabled   bool               `json:"enabled"`
	Match     FirewallMatch      `json:"match"`
	RateLimit *FirewallRateLimit `json:"rate_limit,omitempty"`
	CreatedAt time.Time          `json:"created_at"`
	UpdatedAt time.Time          `json:"updated_at"`
}

// Input returns the rule as an input, to change and pass to
// FirewallClient.UpdateRule.
func (r FirewallRule) Input() FirewallRuleInput {
	return FirewallRuleInput{
		Name: r.Name, Priority: &r.Priority, Action: r.Action, Enabled: &r.Enabled,
		Match: r.Match, RateLimit: r.RateLimit,
	}
}

// FirewallMatch is a rule's conditions. Every condition set must match, and a
// condition with a list matches when any of its entries does. A rule with no
// conditions matches every request.
type FirewallMatch struct {
	// IPs are client addresses or CIDR ranges, IPv4 or IPv6.
	IPs []string `json:"ips,omitempty"`
	// Countries are ISO 3166-1 alpha-2 codes, such as "NG".
	Countries []string `json:"countries,omitempty"`
	// ASNs are the numbers of the networks clients connect from.
	ASNs []int64 `json:"asns,omitempty"`
	// Hosts are hostnames of the service's own.
	Hosts []string `json:"hosts,omitempty"`
	// Methods are HTTP methods, such as "POST".
	Methods []string `json:"methods,omitempty"`
	// PathPrefixes match the start of the request path, without its query.
	PathPrefixes []string `json:"path_prefixes,omitempty"`
	// PathRegex matches the request path, without its query (RE2 syntax).
	PathRegex string `json:"path_regex,omitempty"`
	// Headers must all match.
	Headers []FirewallHeaderMatch `json:"headers,omitempty"`
	// QueryContains matches when the raw query string contains any entry.
	QueryContains []string `json:"query_contains,omitempty"`
}

// FirewallHeaderMatch is one header condition. Names are compared without
// regard to case; values as sent.
type FirewallHeaderMatch struct {
	Name string           `json:"name"`
	Op   FirewallHeaderOp `json:"op"`
	// Value is for FirewallHeaderEquals and FirewallHeaderContains.
	Value string `json:"value,omitempty"`
}

// FirewallRateLimit makes a rule match only once a client has made more than
// Requests matching requests in PeriodSeconds. Clients are counted at each
// edge node, so one spread across nodes gets a higher effective limit.
type FirewallRateLimit struct {
	Requests      int32 `json:"requests"`
	PeriodSeconds int32 `json:"period_seconds"`
}

// UpdateFirewallInput changes a firewall's settings. A nil or empty field
// keeps its value.
type UpdateFirewallInput struct {
	Enabled       *bool                    `json:"enabled,omitempty"`
	Mode          FirewallMode             `json:"mode,omitempty"`
	DefaultAction FirewallAction           `json:"default_action,omitempty"`
	ManagedRules  *UpdateManagedRulesInput `json:"managed_rules,omitempty"`
}

// UpdateManagedRulesInput changes a firewall's managed rules. A nil or empty
// field keeps its value.
type UpdateManagedRulesInput struct {
	Mode             FirewallManagedMode `json:"mode,omitempty"`
	ParanoiaLevel    int32               `json:"paranoia_level,omitempty"`
	AnomalyThreshold int32               `json:"anomaly_threshold,omitempty"`
	InspectBody      *bool               `json:"inspect_body,omitempty"`
	// Exclusions, when not nil, replaces them all; a pointer to an empty
	// slice removes them.
	Exclusions *[]FirewallManagedExclusion `json:"exclusions,omitempty"`
}

// FirewallRuleInput creates or replaces a rule.
type FirewallRuleInput struct {
	Name string `json:"name"`
	// Priority orders the rules, lowest first. Left nil on create, the rule
	// goes last; UpdateRule requires it.
	Priority *int32         `json:"priority,omitempty"`
	Action   FirewallAction `json:"action"`
	// Enabled is true when nil.
	Enabled   *bool              `json:"enabled,omitempty"`
	Match     FirewallMatch      `json:"match"`
	RateLimit *FirewallRateLimit `json:"rate_limit,omitempty"`
}

// FirewallEvents is what a firewall did over a period.
type FirewallEvents struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
	// Summary counts requests by decision.
	Summary []FirewallEventSummary `json:"summary"`
	// Events are newest first.
	Events []FirewallEvent `json:"events"`
}

// FirewallEventSummary is how many requests got one decision.
type FirewallEventSummary struct {
	Action   FirewallAction `json:"action"`
	Enforced bool           `json:"enforced"`
	Requests int64          `json:"requests"`
}

// FirewallEvent is what the firewall did with one client's requests in one
// minute under one rule.
type FirewallEvent struct {
	Minute time.Time `json:"minute"`
	// RuleID is the rule that decided. The default action has the zero UUID.
	RuleID   string `json:"rule_id"`
	RuleName string `json:"rule_name"`
	// ManagedRuleID is the managed rule that flagged the requests, such as
	// 942100, and nil for the service's own rules.
	ManagedRuleID *int32         `json:"managed_rule_id,omitempty"`
	Action        FirewallAction `json:"action"`
	// Enforced is false for a decision made in log mode.
	Enforced bool   `json:"enforced"`
	ClientIP string `json:"client_ip"`
	Country  string `json:"country"`
	ASN      int64  `json:"asn"`
	Host     string `json:"host"`
	Method   string `json:"method"`
	Path     string `json:"path"`
	Requests int64  `json:"requests"`
}

// FirewallEventQuery narrows FirewallClient.Events. The zero value asks for
// the last 24 hours.
type FirewallEventQuery struct {
	// From and To bound the period, at most 31 days. Events are kept for 30.
	From, To time.Time
	// Limit is the most events to return: 200 when zero, at most 1000.
	Limit int
}

// FirewallClient manages a service's edge firewall. Reading is open to every
// workspace member; changes need the owner or developer role.
// Obtain one via Services().Firewall(svcSlug).
type FirewallClient struct {
	client *Client
	path   string
}

// Firewall returns a client for a service's edge firewall.
func (s *ServicesClient) Firewall(svcSlug string) *FirewallClient {
	return &FirewallClient{client: s.client, path: s.svcPath(svcSlug) + "/firewall"}
}

// Get returns the firewall with its rules. A service whose firewall was never
// set up has one that is off.
func (f *FirewallClient) Get(ctx context.Context) (*ServiceFirewall, error) {
	var out ServiceFirewall
	if err := f.client.get(ctx, f.path, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Update switches the firewall on or off, and changes its mode, default action
// and managed rules.
func (f *FirewallClient) Update(ctx context.Context, in UpdateFirewallInput) (*ServiceFirewall, error) {
	var out ServiceFirewall
	if err := f.client.put(ctx, f.path, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CreateRule adds a rule. A firewall can have at most 100.
func (f *FirewallClient) CreateRule(ctx context.Context, in FirewallRuleInput) (*FirewallRule, error) {
	var out FirewallRule
	if err := f.client.post(ctx, f.path+"/rules", in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateRule replaces a rule: every field is set from in. Start from
// FirewallRule.Input to change only some. Priority is required, because the
// API would otherwise move the rule to the front.
func (f *FirewallClient) UpdateRule(ctx context.Context, ruleID string, in FirewallRuleInput) (*FirewallRule, error) {
	if in.Priority == nil {
		return nil, errors.New("updating a firewall rule needs its priority")
	}
	var out FirewallRule
	if err := f.client.put(ctx, f.path+"/rules/"+url.PathEscape(ruleID), in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeleteRule removes a rule. Its past events stay.
func (f *FirewallClient) DeleteRule(ctx context.Context, ruleID string) error {
	return f.client.delete(ctx, f.path+"/rules/"+url.PathEscape(ruleID), nil)
}

// Events returns what the firewall did over a period, newest first.
func (f *FirewallClient) Events(ctx context.Context, q FirewallEventQuery) (*FirewallEvents, error) {
	v := url.Values{}
	if !q.From.IsZero() {
		v.Set("from", q.From.UTC().Format(time.RFC3339))
	}
	if !q.To.IsZero() {
		v.Set("to", q.To.UTC().Format(time.RFC3339))
	}
	if q.Limit > 0 {
		v.Set("limit", strconv.Itoa(q.Limit))
	}
	var out FirewallEvents
	if err := f.client.get(ctx, withQuery(f.path+"/events", v), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// withQuery appends v to path, when it has anything in it.
func withQuery(path string, v url.Values) string {
	if len(v) == 0 {
		return path
	}
	return path + "?" + v.Encode()
}

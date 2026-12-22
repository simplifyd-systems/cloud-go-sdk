package cloud

import (
	"context"
	"time"
)

// ServiceZeroData is a service's #Zerodata setting and the custom domains it
// covers.
type ServiceZeroData struct {
	// Enabled is the service's setting: the mode its domains were last all
	// put in, and the one a domain it adds starts in.
	Enabled bool `json:"enabled"`
	// ChangedAt is when the setting last changed.
	ChangedAt *time.Time `json:"changed_at,omitempty"`
	// Domains are the service's custom domains.
	Domains []ServiceZeroDataDomain `json:"domains"`
	// Headers is whether an HTTP gateway tells its servers which requests
	// arrived zero-rated, with X-Zerodata-Traffic and X-Zerodata-Carrier.
	// Nil for every other kind of service.
	Headers *bool `json:"headers,omitempty"`
}

// ServiceZeroDataDomain is one of a service's custom domains.
type ServiceZeroDataDomain struct {
	Hostname string `json:"hostname"`
	// ZeroData is whether the domain is served from the zero-rated edge.
	ZeroData     bool                `json:"zerodata"`
	Verification *DomainVerification `json:"verification,omitempty"`
}

// The headers an HTTP gateway with ZeroData headers on adds to every request
// it forwards. A visitor's own values under these names are replaced. When a
// request can't be classified both are left out, so treat a missing header as
// unknown.
const (
	// ZeroDataTrafficHeader is "true" when the visitor's mobile network
	// didn't charge them for the request, and "false" otherwise.
	ZeroDataTrafficHeader = "X-Zerodata-Traffic"
	// ZeroDataCarrierHeader is the visitor's mobile network, such as
	// "mtn_nigeria", or "default" for any other network.
	ZeroDataCarrierHeader = "X-Zerodata-Carrier"
	// ZeroDataZeroRatedHeader is ZeroDataTrafficHeader. Gateways no longer
	// send the X-ZeroData-Zero-Rated header it once named.
	//
	// Deprecated: use ZeroDataTrafficHeader.
	ZeroDataZeroRatedHeader = ZeroDataTrafficHeader
)

type setZeroDataInput struct {
	Enabled bool `json:"enabled"`
}

// ZeroData returns a service's #Zerodata setting and its custom domains.
func (s *ServicesClient) ZeroData(ctx context.Context, svcSlug string) (*ServiceZeroData, error) {
	var v ServiceZeroData
	if err := s.client.get(ctx, s.svcPath(svcSlug)+"/zerodata", &v); err != nil {
		return nil, err
	}
	return &v, nil
}

// SetZeroData turns #Zerodata on or off for a service, moving every one of its
// custom domains between the zero-rated and standard edges. It changes DNS, so
// it can be changed again only after a few minutes.
func (s *ServicesClient) SetZeroData(ctx context.Context, svcSlug string, enabled bool) (*ServiceZeroData, error) {
	var v ServiceZeroData
	if err := s.client.put(ctx, s.svcPath(svcSlug)+"/zerodata", setZeroDataInput{Enabled: enabled}, &v); err != nil {
		return nil, err
	}
	return &v, nil
}

// SetZeroDataHeaders switches whether an HTTP gateway adds
// X-Zerodata-Traffic and X-Zerodata-Carrier to every request it forwards,
// so its servers can count and limit each user's free data. It takes effect
// without a deploy. The result's Headers holds the new setting.
func (s *ServicesClient) SetZeroDataHeaders(ctx context.Context, svcSlug string, enabled bool) (*ServiceZeroData, error) {
	var v ServiceZeroData
	if err := s.client.put(ctx, s.svcPath(svcSlug)+"/zerodata/headers", setZeroDataInput{Enabled: enabled}, &v); err != nil {
		return nil, err
	}
	return &v, nil
}

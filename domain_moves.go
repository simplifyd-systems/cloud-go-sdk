package cloud

import "time"

// DomainEdge is the name a custom domain points at. Turning #Zerodata on or
// off moves Name, never your own DNS record.
type DomainEdge struct {
	// Name is the CNAME target to point the domain at.
	Name string `json:"name"`
	// ZeroData is whether the domain is set to be served data-free, and
	// ServedZeroData whether it is right now. They differ while State is
	// "switching".
	ZeroData       bool `json:"zerodata"`
	ServedZeroData bool `json:"served_zerodata"`
	// State is "active", or "switching" after ZeroData changed.
	State string `json:"state"`
	// ChangedAt is when ZeroData last changed.
	ChangedAt *time.Time `json:"changed_at,omitempty"`
}

// Where a domain's move to Simplifyd Cloud stands, as
// DomainACMEDelegation.HTTPS.
const (
	// DomainHTTPSIssuing: its certificate isn't ready. Keep the domain
	// pointing where it does.
	DomainHTTPSIssuing = "issuing"
	// DomainHTTPSReadyToSwitch: its certificate is ready, and it still points
	// elsewhere. It can be pointed here now.
	DomainHTTPSReadyToSwitch = "ready_to_switch"
	// DomainHTTPSLive: it points here, over HTTPS.
	DomainHTTPSLive = "live"
)

// DomainACMEDelegation is the optional record for moving a live domain here
// without downtime. Publish it while the domain still points at its old host,
// wait for HTTPS to be ready_to_switch, and then point the domain at
// DomainEdge.Name. It also proves the domain is the workspace's, in place of
// the verification TXT record.
type DomainACMEDelegation struct {
	// RecordType, RecordName and RecordValue are the CNAME to publish.
	RecordType  string `json:"record_type"`
	RecordName  string `json:"record_name"`
	RecordValue string `json:"record_value"`
	// Delegated is whether the record was found at the last check.
	Delegated bool       `json:"delegated"`
	CheckedAt *time.Time `json:"checked_at,omitempty"`
	// TXT is the record to publish instead, after
	// ServicesClient.RequestCertificateTXT.
	TXT *DomainCertificateTXT `json:"txt,omitempty"`
	// HTTPS is one of the DomainHTTPS values. It is empty when neither record
	// is in use, or when the state couldn't be read.
	HTTPS string `json:"https,omitempty"`
}

// DomainCertificateTXT is a TXT record that proves a domain's certificate.
type DomainCertificateTXT struct {
	RecordType string `json:"record_type"`
	RecordName string `json:"record_name"`
	// RecordValue is empty until the certificate has been ordered.
	RecordValue string `json:"record_value,omitempty"`
	// Until is when the record stops being used.
	Until time.Time `json:"until"`
}

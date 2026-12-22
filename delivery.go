package cloud

import (
	"context"
	"net/url"
)

// UpdateDeliveryInput changes how a static site's or bucket's files are
// delivered. A nil field keeps its value.
type UpdateDeliveryInput struct {
	HTTP2Enabled       *bool `json:"http2_enabled,omitempty"`
	CompressionEnabled *bool `json:"compression_enabled,omitempty"`
}

// SetDelivery changes the site's HTTP/2 and compression settings. They take
// effect when the site is next deployed.
func (c *StaticSitesClient) SetDelivery(ctx context.Context, in UpdateDeliveryInput) (*StaticSite, error) {
	var site StaticSite
	if err := c.services.client.put(ctx, c.base()+"/performance", in, &site); err != nil {
		return nil, err
	}
	return &site, nil
}

// SetDelivery changes a bucket's HTTP/2 and compression settings, for its
// public URL and custom domains. They take effect when the bucket is next
// deployed.
func (c *BucketsClient) SetDelivery(ctx context.Context, in UpdateDeliveryInput) (*S3Bucket, error) {
	var b S3Bucket
	if err := c.services.client.put(ctx, c.base()+"/performance", in, &b); err != nil {
		return nil, err
	}
	return &b, nil
}

// SetDomainRedirect has one of the site's custom domains send visitors to
// another with a permanent redirect that keeps the path and query, such as
// www.example.com to example.com. Both are named by domain or slug. An empty
// target has the domain serve the site again. It takes effect within seconds,
// without a deploy.
func (c *StaticSitesClient) SetDomainRedirect(ctx context.Context, domainOrSlug, target string) (*StaticSite, error) {
	var site StaticSite
	path := c.base() + "/domains/" + url.PathEscape(domainOrSlug)
	if err := c.services.client.patch(ctx, path, map[string]string{"redirect_to": target}, &site); err != nil {
		return nil, err
	}
	return &site, nil
}

// StaticSiteUploadCredentials let an S3 client, such as the AWS CLI or rclone,
// publish a site directly. The key can read and write the site's files and
// nothing else.
type StaticSiteUploadCredentials struct {
	EndpointURL     string `json:"endpoint_url"`
	Region          string `json:"region"`
	BucketName      string `json:"bucket_name"`
	AccessKeyID     string `json:"access_key_id"`
	SecretAccessKey string `json:"secret_access_key"`
}

// UploadCredentials returns the site's S3 upload key, making one on first use.
func (c *StaticSitesClient) UploadCredentials(ctx context.Context) (*StaticSiteUploadCredentials, error) {
	return c.uploadCredentials(ctx, "reveal")
}

// RegenerateUploadCredentials replaces the site's S3 upload key. The old key
// stops working at once.
func (c *StaticSitesClient) RegenerateUploadCredentials(ctx context.Context) (*StaticSiteUploadCredentials, error) {
	return c.uploadCredentials(ctx, "regenerate")
}

func (c *StaticSitesClient) uploadCredentials(ctx context.Context, action string) (*StaticSiteUploadCredentials, error) {
	var out StaticSiteUploadCredentials
	if err := c.services.client.post(ctx, c.base()+"/upload-credentials/"+action, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

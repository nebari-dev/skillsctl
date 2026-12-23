package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"connectrpc.com/connect"
	skillsctlv1 "github.com/nebari-dev/skillsctl/gen/go/skillsctl/v1"
	"github.com/nebari-dev/skillsctl/gen/go/skillsctl/v1/skillsctlv1connect"

	"github.com/nebari-dev/skillsctl/cli/internal/auth"
	"github.com/nebari-dev/skillsctl/internal/skillpkg"
)

// ClientOption configures the API client.
type ClientOption func(*Client)

// WithToken sets the Bearer token for all requests. It is only sent to the
// origin of the client's base URL.
func WithToken(token string) ClientOption {
	return func(c *Client) {
		c.token = token
	}
}

// Client is the skillsctl API client.
type Client struct {
	registry skillsctlv1connect.RegistryServiceClient
	content  skillsctlv1connect.RegistryServiceClient // only for GetSkillContent
	token    string
	baseURL  string
}

// NewClient creates an API client. Pass WithToken to attach auth.
func NewClient(baseURL string, opts ...ClientOption) *Client {
	c := &Client{baseURL: baseURL}
	for _, opt := range opts {
		opt(c)
	}

	transport := http.DefaultTransport
	if c.token != "" {
		transport = &tokenRoundTripper{
			base:    http.DefaultTransport,
			token:   c.token,
			baseURL: baseURL,
		}
	}

	newRegistry := func(content bool) skillsctlv1connect.RegistryServiceClient {
		httpClient := &http.Client{Transport: limitedTransport{base: transport, content: content}}
		// Without this option, connect decompresses the body after its size was
		// limited. net/http still handles gzip, before that.
		return skillsctlv1connect.NewRegistryServiceClient(httpClient, baseURL, connect.WithAcceptCompression("gzip", nil, nil))
	}
	c.registry = newRegistry(false)
	c.content = newRegistry(true)
	return c
}

type tokenRoundTripper struct {
	base    http.RoundTripper
	token   string
	baseURL string
}

// RoundTrip also runs for every redirect the client follows. Adding the header
// here bypasses net/http's own rule of dropping it when the host changes, so the
// destination has to be checked each time.
func (t *tokenRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	origin, err := auth.Origin(t.baseURL)
	if err == nil {
		err = auth.CheckTokenDestination(origin, req.URL)
	}
	if err != nil {
		if req.Body != nil {
			_ = req.Body.Close() // RoundTrip must close the body, even on errors
		}
		return nil, err
	}
	req = req.Clone(req.Context())
	req.Header.Set("Authorization", "Bearer "+t.token)
	return t.base.RoundTrip(req)
}

func (c *Client) ListSkills(ctx context.Context, tags []string, source skillsctlv1.SkillSource) ([]*skillsctlv1.Skill, error) {
	resp, err := c.registry.ListSkills(ctx, connect.NewRequest(&skillsctlv1.ListSkillsRequest{
		Tags:         tags,
		SourceFilter: source,
	}))
	if err != nil {
		return nil, err
	}
	return resp.Msg.Skills, nil
}

// GetSkill returns a skill and the versions that can be installed.
func (c *Client) GetSkill(ctx context.Context, name string) (*skillsctlv1.Skill, []*skillsctlv1.SkillVersion, error) {
	resp, err := c.GetSkillHistory(ctx, name)
	if err != nil {
		return nil, nil, err
	}
	return resp.Skill, resp.Versions, nil
}

// GetSkillHistory also returns the versions that were unpublished.
func (c *Client) GetSkillHistory(ctx context.Context, name string) (*skillsctlv1.GetSkillResponse, error) {
	resp, err := c.registry.GetSkill(ctx, connect.NewRequest(&skillsctlv1.GetSkillRequest{
		Name: name,
	}))
	if err != nil {
		return nil, err
	}
	return resp.Msg, nil
}

// ErrDigestMismatch is returned when downloaded content does not hash to the
// digest it was expected to have.
var ErrDigestMismatch = errors.New("digest mismatch")

// GetSkillContent downloads a skill version and verifies the received bytes.
// The content is hashed locally, so a pinned digest holds even if the server's
// own comparison cannot be trusted. Without a pin the content is checked
// against the digest the server reports, which catches corruption but not a
// server that lies about both.
func (c *Client) GetSkillContent(ctx context.Context, name, version, digest string) ([]byte, *skillsctlv1.SkillVersion, error) {
	return c.download(ctx, &skillsctlv1.GetSkillContentRequest{Name: name, Version: version, Digest: digest})
}

// PreviewSkillContent is like GetSkillContent for the latest version, but the
// registry does not count it as an install.
func (c *Client) PreviewSkillContent(ctx context.Context, name string) ([]byte, *skillsctlv1.SkillVersion, error) {
	return c.download(ctx, &skillsctlv1.GetSkillContentRequest{Name: name, Preview: true})
}

func (c *Client) download(ctx context.Context, req *skillsctlv1.GetSkillContentRequest) ([]byte, *skillsctlv1.SkillVersion, error) {
	resp, err := c.content.GetSkillContent(ctx, connect.NewRequest(req))
	if err != nil {
		return nil, nil, err
	}
	want := req.Digest
	if want == "" {
		// Versions seeded by older servers have no recorded digest.
		want = resp.Msg.Version.GetDigest()
	}
	if got := skillpkg.Digest(resp.Msg.Content); want != "" && got != want {
		return nil, nil, fmt.Errorf("%w: expected %s, got %s", ErrDigestMismatch, want, got)
	}
	return resp.Msg.Content, resp.Msg.Version, nil
}

func (c *Client) PublishSkill(ctx context.Context, name, version, description, changelog string, tags []string, content []byte) (*skillsctlv1.Skill, *skillsctlv1.SkillVersion, error) {
	resp, err := c.registry.PublishSkill(ctx, connect.NewRequest(&skillsctlv1.PublishSkillRequest{
		Name:        name,
		Version:     version,
		Description: description,
		Tags:        tags,
		Changelog:   changelog,
		Content:     content,
	}))
	if err != nil {
		return nil, nil, err
	}
	return resp.Msg.Skill, resp.Msg.Version, nil
}

// UnpublishSkill erases the content of a version, or of every version if version
// is empty, and returns the records.
func (c *Client) UnpublishSkill(ctx context.Context, name, version, reason string) ([]*skillsctlv1.SkillVersion, error) {
	resp, err := c.registry.UnpublishSkill(ctx, connect.NewRequest(&skillsctlv1.UnpublishSkillRequest{
		Name:        name,
		Version:     version,
		Reason:      reason,
		AllVersions: version == "",
	}))
	if err != nil {
		return nil, err
	}
	return resp.Msg.Unpublished, nil
}

// Unpublished returns what the registry says about a version that was
// unpublished, and false if err has another cause.
func Unpublished(err error) (*skillsctlv1.Unpublished, bool) {
	var connectErr *connect.Error
	if !errors.As(err, &connectErr) {
		return nil, false
	}
	for _, detail := range connectErr.Details() {
		if msg, err := detail.Value(); err == nil {
			if u, ok := msg.(*skillsctlv1.Unpublished); ok {
				return u, true
			}
		}
	}
	return nil, false
}

// Package emailsherlock is the official Go client for the EmailSherlock API.
// It verifies one address or a batch, and reads Deliverability checks, DMARC
// and TLS-RPT reports, domain timelines and impersonation scores over HTTPS
// with an API key. See https://www.hostsherlock.com/api/docs.
//
// The HTTP client and models are generated from the OpenAPI spec (sub-package
// genclient); this package is a thin sugar layer over it: APIError with IsXxx
// predicates, ProbeCreditsRemaining / ValidationsRemaining / LastRateLimit, an env-var key fallback, and
// the Verify, Guard, Deliverability, DMARC, TLSRPT, Domains, Lookalike and Impersonation
// services.
package emailsherlock

import (
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Emailsherlock1/go/genclient"
)

const (
	defaultBaseURL = "https://api.emailsherlock.com"
	version        = "0.7.0"
)

// Client talks to the EmailSherlock API. Create one with New. It is safe for
// concurrent use by multiple goroutines.
type Client struct {
	api    *genclient.APIClient
	apiKey string
	cfg    config // resolved options, kept so WithClientID can rebuild

	// Verify holds the verify endpoints; Guard holds the Email-Guard endpoints.
	Verify *VerifyService
	Guard  *GuardService
	// Deliverability holds the Deliverability check endpoints.
	Deliverability *DeliverabilityService
	// DMARC holds the DMARC setup and report endpoints.
	DMARC *DMARCService
	// TLSRPT holds the TLS-RPT report endpoint.
	TLSRPT *TLSRPTService
	// Domains holds the timeline, next-steps and parking endpoints of a domain.
	Domains *DomainsService
	// Lookalike holds the lookalike monitoring endpoints.
	Lookalike *LookalikeService
	// Impersonation holds the impersonation scoring endpoint.
	Impersonation *ImpersonationService

	mu                    sync.Mutex
	probeCreditsRemaining *float64
	validationsRemaining  *int64
	rateLimit             RateLimit
}

// errNoKey is returned (without any network call) when the client has no API key.
var errNoKey = &APIError{
	StatusCode: 0,
	Code:       "config_error",
	Message:    "emailsherlock: no API key provided; pass it to New or set ES_KEY",
}

// ensureKey guards every endpoint so a missing key fails fast, not over the wire.
func (c *Client) ensureKey() error {
	if c.apiKey == "" {
		return errNoKey
	}
	if c.cfg.clientIDSet && c.cfg.clientID <= 0 {
		return errBadClientID
	}
	return nil
}

// errBadClientID is returned (without any network call) when WithClientID got a
// non-positive id. New cannot return an error, so, like a missing key, the
// problem surfaces from every call instead of sending a bad header.
var errBadClientID = &APIError{
	StatusCode: 0,
	Code:       "config_error",
	Message:    "emailsherlock: client id must be a positive integer",
}

// Option configures a Client.
type Option func(*config)

type config struct {
	baseURL     string
	httpClient  *http.Client
	clientID    int64
	clientIDSet bool
}

// WithBaseURL overrides the API base URL (e.g. a staging host).
func WithBaseURL(u string) Option {
	return func(c *config) { c.baseURL = strings.TrimRight(u, "/") }
}

// WithHTTPClient injects a custom *http.Client (timeouts, transport, proxy).
func WithHTTPClient(h *http.Client) Option {
	return func(c *config) { c.httpClient = h }
}

// WithClientID makes the client work inside one tenant of a provider account:
// it sends the X-Client-Id header on every request. Only a provider key may
// name a tenant (the id of one of its own tenants); any other key gets a 400
// client_id_not_allowed. A non-positive id is a config error: New still
// returns a client, and every call on it returns an *APIError with Code
// "config_error" before any request is made. Without this option the header is
// never sent.
func WithClientID(id int64) Option {
	return func(c *config) { c.clientID, c.clientIDSet = id, true }
}

// New creates a Client. If apiKey is empty it falls back to the ES_KEY or
// EMAILSHERLOCK_API_KEY environment variable.
func New(apiKey string, opts ...Option) *Client {
	if apiKey == "" {
		apiKey = os.Getenv("ES_KEY")
	}
	if apiKey == "" {
		apiKey = os.Getenv("EMAILSHERLOCK_API_KEY")
	}

	cfg := config{
		baseURL:    defaultBaseURL,
		httpClient: &http.Client{Timeout: 30 * time.Second},
	}
	for _, o := range opts {
		o(&cfg)
	}
	return newFromConfig(apiKey, cfg)
}

func newFromConfig(apiKey string, cfg config) *Client {
	gc := genclient.NewConfiguration()
	gc.Servers = genclient.ServerConfigurations{{URL: cfg.baseURL}}
	gc.HTTPClient = cfg.httpClient
	gc.UserAgent = "emailsherlock-go/" + version
	gc.AddDefaultHeader("X-API-Key", apiKey)
	if cfg.clientIDSet && cfg.clientID > 0 {
		gc.AddDefaultHeader("X-Client-Id", strconv.FormatInt(cfg.clientID, 10))
	}

	c := &Client{api: genclient.NewAPIClient(gc), apiKey: apiKey, cfg: cfg}
	c.Verify = &VerifyService{client: c}
	c.Guard = &GuardService{client: c}
	c.Deliverability = &DeliverabilityService{client: c}
	c.DMARC = &DMARCService{client: c}
	c.TLSRPT = &TLSRPTService{client: c}
	c.Domains = &DomainsService{client: c}
	c.Lookalike = &LookalikeService{client: c}
	c.Impersonation = &ImpersonationService{client: c}
	return c
}

// WithClientID returns a new Client that works inside the given tenant, with the
// same key, base URL and HTTP client. The receiver is unchanged and the two keep
// separate balance / LastRateLimit state. A non-positive id behaves as
// in the WithClientID option.
func (c *Client) WithClientID(id int64) *Client {
	cfg := c.cfg
	cfg.clientID, cfg.clientIDSet = id, true
	return newFromConfig(c.apiKey, cfg)
}

// ClientID returns the tenant id the client sends as X-Client-Id, or 0 if none.
func (c *Client) ClientID() int64 {
	if c.cfg.clientIDSet && c.cfg.clientID > 0 {
		return c.cfg.clientID
	}
	return 0
}

// ProbeCreditsRemaining returns the probe credits left, as the most recent
// response that carried the balance reported it (X-Probe-Credits-Remaining, or
// its older name X-Credits-Remaining), or nil if none has yet. Probe credits pay
// for deep verify of catch-all and unknown addresses.
func (c *Client) ProbeCreditsRemaining() *float64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.probeCreditsRemaining
}

// ValidationsRemaining returns the free standard verifies left this month, as
// the most recent response that carried the balance reported it
// (X-Validations-Remaining, or its older name X-Verify-Free-Remaining). The API
// omits the header on a paid plan, where standard verify is unlimited, so it
// stays nil there.
func (c *Client) ValidationsRemaining() *int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.validationsRemaining
}

// CreditsRemaining returns the same value as ProbeCreditsRemaining, under the
// name this SDK used before the API split the two balances.
//
// Deprecated: since 0.5.0, use ProbeCreditsRemaining or ValidationsRemaining.
func (c *Client) CreditsRemaining() *float64 {
	return c.ProbeCreditsRemaining()
}

// LastRateLimit returns the rate-limit window after the most recent request.
func (c *Client) LastRateLimit() RateLimit {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.rateLimit
}

// do captures the response meta headers and maps any raw-client error to an
// *APIError. Execute() returns (*T, *http.Response, error), which lines up with
// this signature so call sites read `return do(c, ...Execute())`.
func do[T any](c *Client, val *T, resp *http.Response, err error) (*T, error) {
	if resp != nil {
		c.captureMeta(resp.Header)
	}
	if err != nil {
		return nil, c.toAPIError(resp, err)
	}
	return val, nil
}

func (c *Client) captureMeta(h http.Header) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if f := parseFloatHeader(h, "X-Probe-Credits-Remaining", "X-Credits-Remaining"); f != nil {
		c.probeCreditsRemaining = f
	}
	if n := parseIntHeader(h, "X-Validations-Remaining", "X-Verify-Free-Remaining"); n != nil {
		c.validationsRemaining = n
	}
	if h.Get("X-RateLimit-Limit") != "" {
		c.rateLimit = RateLimit{
			Limit:     parseIntHeader(h, "X-RateLimit-Limit"),
			Remaining: parseIntHeader(h, "X-RateLimit-Remaining"),
			Reset:     parseIntHeader(h, "X-RateLimit-Reset"),
		}
	}
}

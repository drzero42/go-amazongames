package amazongames

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"
)

// Service names one of Amazon's services. It says where an error came from
// and which service a pace applies to.
type Service string

// Amazon's services, as this client calls them.
const (
	// ServiceSignIn registers a device, renews its sign-in and deregisters
	// it.
	ServiceSignIn Service = "sign-in"
	// ServiceLibrary tells what an account owns.
	ServiceLibrary Service = "library"
)

// Identity is what the client presents itself as. Amazon's services answer
// the Amazon Games app, so the default is the app's own identity.
//
// A sign-in belongs to a device registered under DeviceType: a pending
// sign-in is finished by a client with the device type it was started with.
type Identity struct {
	DeviceType  string
	AppName     string
	AppVersion  string
	DeviceModel string
	OSVersion   string
	// LibraryUserAgent is the user-agent sent to the library service. The
	// sign-in service is sent none of the client's own.
	LibraryUserAgent string
	// KeyID is the key id the library service is asked with. Amazon refuses
	// one it does not know.
	KeyID string
}

// AppIdentity returns the identity of the Amazon Games app for Windows,
// which is what a [Client] uses unless [WithIdentity] says otherwise. The
// values are not a player's secret: they identify Amazon's own app.
func AppIdentity() Identity {
	return Identity{
		DeviceType:  "A2UMVHOX7UP4V7",
		AppName:     "AGSLauncher for Windows",
		AppVersion:  "1.0.0",
		DeviceModel: "Windows",
		OSVersion:   "10.0.19044.0",

		LibraryUserAgent: "com.amazon.agslauncher.win/3.0.9202.1",
		KeyID:            "d5dc8b8b-86c8-4fc4-ae93-18c0def5314d",
	}
}

// Endpoints are the addresses of Amazon's services: scheme and host, with no
// trailing slash.
type Endpoints struct {
	// SignIn is the service that registers, renews and deregisters.
	SignIn string
	// Library is the service that tells what an account owns.
	Library string
	// Web is Amazon's website, where the player signs in with a browser.
	// Amazon has the sign-in page on amazon.com only.
	Web string
}

// DefaultEndpoints returns the addresses a [Client] uses unless
// [WithEndpoints] says otherwise.
func DefaultEndpoints() Endpoints {
	return Endpoints{
		SignIn:  "https://api.amazon.com",
		Library: "https://gaming.amazon.com",
		Web:     "https://www.amazon.com",
	}
}

// The defaults a Client is made with. Nothing is known about how fast
// Amazon may be called, so the pace and the patience are the client's own.
const (
	defaultPace        = 150 * time.Millisecond
	defaultPatience    = 2 * time.Minute
	defaultFreshMargin = 5 * time.Minute
)

// Client calls Amazon's services. It holds how to call them and nothing
// about a player: every call is given the sign-in to use. A Client is safe
// for use by several goroutines, which then share its pace.
type Client struct {
	http        *http.Client
	identity    Identity
	endpoints   Endpoints
	deviceName  *string
	patience    time.Duration
	freshMargin time.Duration

	pacers map[Service]*pacer

	// now and sleep are replaced in tests.
	now   func() time.Time
	sleep func(ctx context.Context, d time.Duration) error
}

// Option changes how a [Client] is made.
type Option func(*Client)

// WithIdentity replaces the app identity, for when Amazon stops accepting
// the one built in. Fields left empty keep their default.
func WithIdentity(id Identity) Option {
	return func(c *Client) {
		keep(&c.identity.DeviceType, id.DeviceType)
		keep(&c.identity.AppName, id.AppName)
		keep(&c.identity.AppVersion, id.AppVersion)
		keep(&c.identity.DeviceModel, id.DeviceModel)
		keep(&c.identity.OSVersion, id.OSVersion)
		keep(&c.identity.LibraryUserAgent, id.LibraryUserAgent)
		keep(&c.identity.KeyID, id.KeyID)
	}
}

// WithEndpoints replaces the addresses of Amazon's services, for when Amazon
// moves one. Fields left empty keep their default.
func WithEndpoints(e Endpoints) Option {
	return func(c *Client) {
		keep(&c.endpoints.SignIn, e.SignIn)
		keep(&c.endpoints.Library, e.Library)
		keep(&c.endpoints.Web, e.Web)
	}
}

// keep sets *to to from unless from is empty.
func keep(to *string, from string) {
	if from != "" {
		*to = from
	}
}

// WithDeviceName names the device that signing in registers on the player's
// Amazon account. Without it the client sends no name and Amazon names the
// device itself, after the account holder.
func WithDeviceName(name string) Option {
	return func(c *Client) {
		if name != "" {
			c.deviceName = &name
		}
	}
}

// WithPace sets the shortest time between the starts of two requests to one
// service. The default is one request every 150 milliseconds to each. Zero means no
// pause.
func WithPace(s Service, interval time.Duration) Option {
	return func(c *Client) {
		if p, ok := c.pacers[s]; ok && interval >= 0 {
			p.interval = interval
		}
	}
}

// WithRateLimitPatience sets how long one request may wait, in all, for
// Amazon to lift a rate limit before the call fails with a
// [*RateLimitError]. The default is two minutes. Zero means a rate limit
// fails the call at once. The context given to a call bounds the waiting as
// well.
func WithRateLimitPatience(d time.Duration) Option {
	return func(c *Client) {
		if d >= 0 {
			c.patience = d
		}
	}
}

// WithFreshMargin sets how long before its access token runs out
// [Client.Fresh] renews a sign-in. The default is five minutes, of the hour
// an access token lives.
func WithFreshMargin(d time.Duration) Option {
	return func(c *Client) {
		if d >= 0 {
			c.freshMargin = d
		}
	}
}

// New makes a Client that sends every request through httpClient. The Client
// adds no transport, timeout or retry of its own to it.
func New(httpClient *http.Client, opts ...Option) (*Client, error) {
	if httpClient == nil {
		return nil, errors.New("amazongames: New needs an *http.Client")
	}
	c := &Client{
		http:        httpClient,
		identity:    AppIdentity(),
		endpoints:   DefaultEndpoints(),
		patience:    defaultPatience,
		freshMargin: defaultFreshMargin,
		pacers: map[Service]*pacer{
			ServiceSignIn:  {interval: defaultPace},
			ServiceLibrary: {interval: defaultPace},
		},
		now:   time.Now,
		sleep: sleep,
	}
	for _, opt := range opts {
		opt(c)
	}
	return c, nil
}

// pacer spaces out the requests to one service.
type pacer struct {
	interval time.Duration

	mu   sync.Mutex
	next time.Time // the earliest the next request may start
}

// reserve returns how long the caller must wait before its request, and
// books the slot after it.
func (p *pacer) reserve(now time.Time) time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	start := now
	if p.next.After(start) {
		start = p.next
	}
	p.next = start.Add(p.interval)
	return start.Sub(now)
}

// hold keeps every request to the service back until at least t.
func (p *pacer) hold(t time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if t.After(p.next) {
		p.next = t
	}
}

// sleep waits for d or until ctx is done.
func sleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

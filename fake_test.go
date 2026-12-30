package amazongames

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// received is one request the fake Amazon received.
type received struct {
	Method string
	Path   string
	Header http.Header
	Body   []byte
}

// json reads the body as a JSON document.
func (r received) json(t *testing.T) map[string]any {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal(r.Body, &doc); err != nil {
		t.Fatalf("the body is not a JSON document: %v", err)
	}
	return doc
}

// fake is a stand-in for Amazon: one server answering for every service, as
// docs/amazon-games-services.md says Amazon does.
type fake struct {
	srv *httptest.Server
	// handle answers a request. A test that needs the fake to answer may
	// set it after newFake.
	handle func(w http.ResponseWriter, r received)

	mu       sync.Mutex
	requests []received
	// waits are the pauses the client asked for instead of sleeping, and
	// elapsed is their sum.
	waits   []time.Duration
	elapsed time.Duration
}

// seen returns the requests received so far.
func (f *fake) seen() []received {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]received(nil), f.requests...)
}

// waited returns the pauses the client has taken so far.
func (f *fake) waited() []time.Duration {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]time.Duration(nil), f.waits...)
}

// testNow is where the client's clock stands in a test.
var testNow = time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)

// newFake starts a fake Amazon that answers with handle, and a Client that
// talks to it without pausing: the pauses it would take are recorded. The
// client's clock stands at testNow, and moves on only by what the client
// waits.
func newFake(t *testing.T, handle func(w http.ResponseWriter, r received), opts ...Option) (*Client, *fake) {
	t.Helper()
	f := &fake{handle: handle}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, hr *http.Request) {
		body, err := io.ReadAll(hr.Body)
		if err != nil {
			t.Errorf("reading the request: %v", err)
		}
		r := received{Method: hr.Method, Path: hr.URL.Path, Header: hr.Header, Body: body}
		f.mu.Lock()
		f.requests = append(f.requests, r)
		f.mu.Unlock()
		f.handle(w, r)
	}))
	t.Cleanup(f.srv.Close)

	all := []Option{
		WithEndpoints(Endpoints{SignIn: f.srv.URL, Library: f.srv.URL}),
		WithPace(ServiceSignIn, 0),
		WithPace(ServiceLibrary, 0),
	}
	c, err := New(f.srv.Client(), append(all, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	c.now = func() time.Time {
		f.mu.Lock()
		defer f.mu.Unlock()
		return testNow.Add(f.elapsed)
	}
	c.sleep = func(ctx context.Context, d time.Duration) error {
		if d > 0 {
			f.mu.Lock()
			f.waits = append(f.waits, d)
			f.elapsed += d
			f.mu.Unlock()
		}
		return ctx.Err()
	}
	return c, f
}

// testSignIn is a sign-in the fake accepts, good for an hour of the test's
// clock.
func testSignIn() SignIn {
	return SignIn{
		AccessToken:       "Atna|access-1",
		RefreshToken:      "Atnr|refresh-1",
		ExpiresAt:         testNow.Add(time.Hour),
		DevicePrivateKey:  "-----BEGIN PRIVATE KEY-----key-1",
		ADPToken:          "{enc:adp-1}",
		AccountID:         "amzn1.account.TEST",
		UserID:            "amzn1.account.TEST",
		Name:              "Player One",
		GivenName:         "Player",
		HomeRegion:        "NA",
		AccountPool:       "Amazon",
		AgeClassification: "ADULT",
		DeviceName:        "Player's Amazon Games",
		DeviceSerial:      "0123456789abcdef0123456789abcdef",
		DeviceType:        "A2UMVHOX7UP4V7",
	}
}

// answer writes a JSON answer. A string is sent as it is; anything else is
// marshalled.
func answer(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if s, ok := v.(string); ok {
		_, _ = io.WriteString(w, s)
		return
	}
	_ = json.NewEncoder(w).Encode(v)
}

// checkKind fails the test unless err is of the kind want and of no other.
func checkKind(t *testing.T, err error, want Sentinel) {
	t.Helper()
	if err == nil {
		t.Fatalf("there is no error, want one of kind %q", want)
	}
	for _, kind := range []Sentinel{
		ErrNoCode, ErrCodeRefused, ErrSignInAgain, ErrUnauthorized, ErrRateLimited, ErrUnreachable, ErrUnexpectedAnswer,
	} {
		if got := errors.Is(err, kind); got != (kind == want) {
			t.Errorf("errors.Is(err, %q) = %v, want the kind to be %q; err = %v", kind, got, want, err)
		}
	}
}

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	amazongames "github.com/drzero42/go-amazongames"
)

// entitlementsPath is where the library service is asked what an account
// owns.
const entitlementsPath = "/api/distribution/entitlements"

// answer is what the library service answered one request with, as far as
// the report needs it. It holds the entitlements, which the report counts
// and reads field names from, and never a token.
type answer struct {
	status      int
	contentType string
	// isJSON says the body was a JSON object, and fields are its top-level
	// fields with the shape of each value.
	isJSON bool
	fields []string
	// hasList says the answer had a list of entitlements.
	hasList      bool
	entitlements []json.RawMessage
	// further says what the answer said of a further page.
	further string
	// errorType is the answer's __type, which is how the library service
	// names a refusal.
	errorType string
	// headers are the names of the answer's HTTP headers, without their
	// values: a limit on how fast Amazon may be asked would show there.
	headers []string
}

// describe reads one answer of the library service. It returns the token of
// the further page apart from the answer, for the caller to ask with or to
// drop.
func describe(status int, header http.Header, body []byte) (answer, *string) {
	a := answer{status: status, contentType: header.Get("Content-Type")}
	for name := range header {
		a.headers = append(a.headers, safeKey(name))
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(body, &doc); err != nil || doc == nil {
		return a, nil
	}
	a.isJSON = true
	for name, value := range doc {
		a.fields = append(a.fields, safeKey(name)+" ("+shape(value)+")")
	}
	if raw, ok := doc["entitlements"]; ok {
		if err := json.Unmarshal(raw, &a.entitlements); err == nil && a.entitlements != nil {
			a.hasList = true
		}
	}
	if raw, ok := doc["__type"]; ok {
		var name string
		if err := json.Unmarshal(raw, &name); err == nil && plainName.MatchString(name) {
			a.errorType = name
		}
	}
	raw, ok := doc["nextToken"]
	if !ok {
		a.further = "names no further page"
		return a, nil
	}
	var token *string
	if err := json.Unmarshal(raw, &token); err != nil {
		a.further = "has a nextToken that is no text"
		return a, nil
	}
	switch {
	case token == nil:
		a.further = "has a nextToken that is null"
	case *token == "":
		a.further = "has an empty nextToken"
	default:
		a.further = "names a further page"
	}
	return a, token
}

// recorder is the transport the client's requests go through. It passes
// every request on as it is and keeps a description of each answer of the
// library service, so that the report can say what Amazon sent also when the
// client could not read it.
type recorder struct {
	next http.RoundTripper

	mu    sync.Mutex
	seen  map[string]bool // tokens of further pages named so far
	pages []answer
}

// RoundTrip implements http.RoundTripper.
func (r *recorder) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := r.next.RoundTrip(req)
	if err != nil || req.URL.Path != entitlementsPath {
		return resp, err
	}
	body, err := io.ReadAll(resp.Body)
	closeErr := resp.Body.Close()
	if err != nil {
		return nil, err
	}
	if closeErr != nil {
		return nil, closeErr
	}
	resp.Body = io.NopCloser(bytes.NewReader(body))

	a, token := describe(resp.StatusCode, resp.Header, body)
	r.mu.Lock()
	defer r.mu.Unlock()
	if token != nil && *token != "" {
		if r.seen == nil {
			r.seen = map[string]bool{}
		}
		if r.seen[*token] {
			a.further = "names a further page that was asked for already"
		}
		r.seen[*token] = true
	}
	r.pages = append(r.pages, a)
	return resp, nil
}

// answers returns the library service's answers so far.
func (r *recorder) answers() []answer {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]answer(nil), r.pages...)
}

// probe asks the library service what the client does not ask: the library
// request with a syncPoint.
type probe struct {
	http *http.Client
	// endpoint is the library service's address, or empty for Amazon's.
	endpoint string
	pause    time.Duration
	// maxPages is where following further pages stops.
	maxPages int
}

// question is one date to ask "what changed since" with.
type question struct {
	label string
	since int64
}

// sinceAnswer is what the library service answered a question with: every
// page of it that was read.
type sinceAnswer struct {
	label string
	pages []answer
	// stopped says why the pages end before the last one, if they do.
	stopped string
}

// since asks what the account gained or lost since q, and follows further
// pages as the library call does.
func (p *probe) since(ctx context.Context, signIn amazongames.SignIn, q question) sinceAnswer {
	got := sinceAnswer{label: q.label}
	var next *string
	asked := map[string]bool{}
	for {
		if err := sleep(ctx, p.pause); err != nil {
			got.stopped = "the run was interrupted"
			return got
		}
		a, token, err := p.ask(ctx, signIn, &q.since, next, deviceHash(signIn))
		if err != nil {
			got.stopped = "a request got no answer from Amazon"
			return got
		}
		got.pages = append(got.pages, a)
		switch {
		case a.status != http.StatusOK || !a.hasList:
			got.stopped = "the answer was not a page of entitlements"
		case token == nil || *token == "":
			return got
		case asked[*token]:
			got.stopped = "the answer named a page that was asked for already"
		case len(got.pages) >= p.maxPages:
			got.stopped = "there were more pages than the library has"
		}
		if got.stopped != "" {
			return got
		}
		asked[*token] = true
		next = token
	}
}

// deviceHash is the hardwareHash of the device a sign-in belongs to, as the
// client sends it.
func deviceHash(signIn amazongames.SignIn) string {
	sum := sha256.Sum256([]byte(signIn.DeviceSerial))
	return strings.ToUpper(hex.EncodeToString(sum[:]))
}

// wrongHash asks for the first page of the library with a hardwareHash that
// is no device's: 64 zeros. Whether Amazon checks the hash for an account
// that owns something is not known.
func (p *probe) wrongHash(ctx context.Context, signIn amazongames.SignIn) (answer, error) {
	if err := sleep(ctx, p.pause); err != nil {
		return answer{}, err
	}
	a, _, err := p.ask(ctx, signIn, nil, nil, strings.Repeat("0", 64))
	return a, err
}

// ask sends the library request of docs/amazon-games-services.md with a
// syncPoint, and describes the answer.
//
// since is the syncPoint, or nil for none, which asks for the library.
func (p *probe) ask(ctx context.Context, signIn amazongames.SignIn, since *int64, next *string, hardwareHash string) (answer, *string, error) {
	identity := amazongames.AppIdentity()
	endpoint := p.endpoint
	if endpoint == "" {
		endpoint = amazongames.DefaultEndpoints().Library
	}
	body, err := json.Marshal(map[string]any{
		"Operation":       "GetEntitlements",
		"clientId":        "Sonic",
		"syncPoint":       since,
		"nextToken":       next,
		"maxResults":      50,
		"productIdFilter": nil,
		"keyId":           identity.KeyID,
		"hardwareHash":    hardwareHash,
	})
	if err != nil {
		return answer{}, nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint+entitlementsPath, bytes.NewReader(body))
	if err != nil {
		return answer{}, nil, err
	}
	req.Header.Set("X-Amz-Target", "com.amazon.animusdistributionservice.entitlement.AnimusEntitlementsService.GetEntitlements")
	req.Header.Set("x-amzn-token", signIn.AccessToken)
	req.Header.Set("User-Agent", identity.LibraryUserAgent)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Content-Encoding", "amz-1.0")

	resp, err := p.http.Do(req)
	if err != nil {
		return answer{}, nil, err
	}
	defer resp.Body.Close()
	got, err := io.ReadAll(resp.Body)
	if err != nil {
		return answer{}, nil, err
	}
	a, token := describe(resp.StatusCode, resp.Header, got)
	return a, token, nil
}

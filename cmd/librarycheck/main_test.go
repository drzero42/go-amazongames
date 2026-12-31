package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	amazongames "github.com/drzero42/go-amazongames"
)

// pasted is what the player pastes after signing in.
const pasted = "https://www.amazon.com/?openid.oa2.authorization_code=CODE-1&openid.mode=id_res\n"

// private is what the fake Amazon sends that a report must never hold.
var private = []string{
	"Hidden Title", "Rare Bundle", "-site.example", "amzn1.account", "product.0", "entid-", "2024-01", "Atna|", "Atnr|", "Player", "token-page",
	"0123456789abcdef", "CODE-1",
}

// fakeAmazon answers as docs/amazon-games-services.md says Amazon does, for
// an account that owns 55 things: a library of two pages.
type fakeAmazon struct {
	srv *httptest.Server
	// failPage2 makes the second page of the library a 500.
	failPage2 bool
	// onSince is called when a request with a syncPoint arrives.
	onSince func()

	mu           sync.Mutex
	deregistered int
	sinceAsked   int
	wrongHashes  int
}

func newFakeAmazon(t *testing.T) *fakeAmazon {
	t.Helper()
	f := &fakeAmazon{}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func entitlement(i int) map[string]any {
	line := "Game"
	if i%20 == 0 {
		line = "DLC"
	}
	e := map[string]any{
		"id":        fmt.Sprintf("entid-%d", i),
		"acquired":  fmt.Sprintf("2024-01-%02dT10:00:%02dZ", 1+i%28, i%60),
		"ownerName": "Player One",
		"site":      fmt.Sprintf("https://www.game-%d-site.example/play", i),
		"icon":      fmt.Sprintf("https://m.media-amazon.com/images/%d.jpg", i),
		"product": map[string]any{
			"id":          fmt.Sprintf("amzn1.adg.product.%08d-aaaa", i),
			"title":       fmt.Sprintf("Hidden Title %d", i),
			"productLine": line,
		},
	}
	if i < 2 {
		e["bundle"] = fmt.Sprintf("Rare Bundle %d", i)
	}
	return e
}

func (f *fakeAmazon) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	w.Header().Set("Content-Type", "application/json")
	switch r.URL.Path {
	case "/auth/register":
		_ = json.NewEncoder(w).Encode(map[string]any{"response": map[string]any{"success": map[string]any{
			"tokens": map[string]any{"bearer": map[string]any{
				"access_token": "Atna|access-1", "refresh_token": "Atnr|refresh-1", "expires_in": "3600",
			}},
			"customer_id": "amzn1.account.TEST",
			"extensions": map[string]any{
				"customer_info": map[string]any{"user_id": "amzn1.account.TEST", "name": "Player One", "given_name": "Player"},
				"device_info":   map[string]any{"device_serial_number": "0123456789abcdef0123456789abcdef"},
			},
		}}})
	case "/auth/deregister":
		f.mu.Lock()
		f.deregistered++
		f.mu.Unlock()
		_, _ = io.WriteString(w, `{"request_id":"r-1","response":{"success":{}}}`)
	case entitlementsPath:
		var asked struct {
			SyncPoint *int64  `json:"syncPoint"`
			Hash      string  `json:"hardwareHash"`
			NextToken *string `json:"nextToken"`
		}
		if err := json.Unmarshal(body, &asked); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if asked.Hash == strings.Repeat("0", 64) {
			f.mu.Lock()
			f.wrongHashes++
			f.mu.Unlock()
		}
		if asked.SyncPoint != nil {
			f.mu.Lock()
			f.sinceAsked++
			f.mu.Unlock()
			if f.onSince != nil {
				f.onSince()
			}
			// The fake counts in milliseconds: anything smaller is long ago.
			if *asked.SyncPoint >= 1e12 {
				gained := entitlement(900)
				gained["state"] = "LIVE"
				_ = json.NewEncoder(w).Encode(map[string]any{"entitlements": []any{gained}})
				return
			}
		}
		from, to, next := 0, 50, "token-page-2"
		if asked.NextToken != nil {
			if f.failPage2 {
				w.Header()["Content-Type"] = nil // no sniffing: Amazon sends none
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = io.WriteString(w, "<InternalFailure/>")
				return
			}
			from, to, next = 50, 55, ""
		}
		page := map[string]any{"entitlements": []any{}}
		for i := from; i < to; i++ {
			page["entitlements"] = append(page["entitlements"].([]any), entitlement(i))
		}
		if next != "" {
			page["nextToken"] = next
		}
		_ = json.NewEncoder(w).Encode(page)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

// check runs the program against the fake with what the player types, and
// returns what it printed.
func (f *fakeAmazon) check(ctx context.Context, typed string) (string, bool) {
	var out bytes.Buffer
	ok := run(ctx, settings{
		transport: f.srv.Client().Transport,
		endpoints: amazongames.Endpoints{SignIn: f.srv.URL, Library: f.srv.URL},
		options: []amazongames.Option{
			amazongames.WithPace(amazongames.ServiceSignIn, 0),
			amazongames.WithPace(amazongames.ServiceLibrary, 0),
		},
		in:  strings.NewReader(typed),
		out: &out,
		now: time.Now,
	})
	return out.String(), ok
}

func wants(t *testing.T, out string, all ...string) {
	t.Helper()
	for _, want := range all {
		if !strings.Contains(out, want) {
			t.Errorf("the output lacks %q:\n%s", want, out)
		}
	}
}

// reportOf returns the report out of everything the program printed.
func reportOf(t *testing.T, out string) string {
	t.Helper()
	_, rest, found := strings.Cut(out, reportStarts)
	if !found {
		t.Fatalf("there is no report:\n%s", out)
	}
	return rest
}

func TestReportDescribesTheLibraryWithoutWhatItHolds(t *testing.T) {
	f := newFakeAmazon(t)
	out, ok := f.check(context.Background(), pasted+"\n")
	if !ok {
		t.Errorf("the run failed:\n%s", out)
	}
	rep := reportOf(t, out)
	wants(t, rep,
		"55 entitlements, 55 different entitlement ids, 55 different products",
		"1: status 200; application/json; 50 entitlements; names a further page",
		"2: status 200; application/json; 5 entitlements; names no further page",
		"nextToken (text of 12 characters)",
		"product.productLine: in 55 of 55; text; Game x52, DLC x3",
		"product.title: in 55 of 55; text; 55 different values, which look like: text of 14 to 15 characters x55",
		"product.id: in 55 of 55; text; 55 different values, which look like: an id that starts amzn1.adg.product. x55",
		"acquired: in 55 of 55; text; 55 different values, which look like: a date and time x55",
		"The names of the HTTP headers of those answers: Content-Length, Content-Type, Date",
		// Every address has a host of its own, which would name the game.
		"site: in 55 of 55; text; 55 different values, which look like: an address x55",
		"icon: in 55 of 55; text; 55 different values, which look like: an address at m.media-amazon.com x55",
		// Too few entitlements carry it for its values to be shown.
		"bundle: in 2 of 55; text; 2 different values, which look like: text of 13 characters x2",
		// It names the account, so it is shown as its shape.
		"ownerName: in 55 of 55; text; text of 10 characters x55",
		// Seconds are long ago to the fake, so everything changed since.
		"SINCE The start of the run, as seconds",
		"Entitlements: 55. In the library read at the start: 55. Not in it: 0.",
		// Milliseconds are understood, and one thing was gained since.
		"Entitlements: 1. In the library read at the start: 0. Not in it: 1.",
		"state: in 1 of 1; text; 1 different values, which look like: text of 4 characters x1",
		"THE CLAIM: skipped",
		"With the device's own hash that page held 50 entitlements.",
	)
	for _, secret := range private {
		if strings.Contains(rep, secret) {
			t.Errorf("the report holds %q:\n%s", secret, rep)
		}
	}
	if f.wrongHashes != 1 {
		t.Errorf("a wrong hardwareHash was asked with %d times, want once", f.wrongHashes)
	}
	if f.deregistered != 1 {
		t.Errorf("the device was signed out %d times, want once", f.deregistered)
	}
}

func TestAFailedLibraryIsReportedAndSignedOut(t *testing.T) {
	f := newFakeAmazon(t)
	f.failPage2 = true
	out, ok := f.check(context.Background(), pasted+"\n")
	if ok {
		t.Error("the run succeeded, want it to fail")
	}
	rep := reportOf(t, out)
	wants(t, rep,
		"The client's library call FAILED: ErrUnexpectedAnswer, the library service answered 500",
		"1: status 200; application/json; 50 entitlements; names a further page",
		"2: status 500; no content type; the body is no JSON object",
		"from the 50 entitlements in those answers",
	)
	if strings.Contains(rep, "SINCE") || f.sinceAsked != 0 || f.wrongHashes != 0 {
		t.Errorf("a syncPoint was asked with after the library failed:\n%s", rep)
	}
	if f.deregistered != 1 {
		t.Errorf("the device was signed out %d times, want once", f.deregistered)
	}
}

func TestAClaimIsAskedAbout(t *testing.T) {
	f := newFakeAmazon(t)
	out, ok := f.check(context.Background(), pasted+"claimed\n")
	if !ok {
		t.Errorf("the run failed:\n%s", out)
	}
	wants(t, reportOf(t, out),
		"THE CLAIM: the player says a game was claimed",
		"SINCE The start of the run, as seconds, asked after the claim",
		"SINCE The start of the run, as milliseconds, asked after the claim",
	)
	if f.sinceAsked != 7+3+2+2 {
		// Seven questions, of which four get the two pages of the whole
		// library, then two more, of which one does.
		t.Errorf("a syncPoint was asked with %d times, want 14", f.sinceAsked)
	}
}

func TestAnInterruptedRunSignsOut(t *testing.T) {
	f := newFakeAmazon(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f.onSince = cancel
	out, _ := f.check(ctx, pasted+"\n")
	reportOf(t, out)
	if f.deregistered != 1 {
		t.Errorf("the device was signed out %d times, want once:\n%s", f.deregistered, out)
	}
}

func TestOnlyHarmlessValuesArePrinted(t *testing.T) {
	r := &report{secrets: secretsOf(amazongames.SignIn{Name: "Player One", AccountID: "amzn1.account.ABCDEF"})}
	for _, c := range []struct {
		v    value
		want string
	}{
		{value{"text", "GAME"}, "GAME"},
		{value{"text", "en-US"}, "en-US"},
		{value{"text", ""}, `""`},
		{value{"number", "3"}, "3"},
		{value{"true or false", "true"}, "true"},
		{value{"text", "player"}, "text of 6 characters"},
		{value{"text", "ABCDEF"}, "text of 6 characters"},
		{value{"text", "someone@example.com"}, "text of 19 characters"},
		{value{"text", "2026-12-30"}, "a date"},
		{value{"text", "https://m.media-amazon.com/images/abc123456.jpg"}, "an address at m.media-amazon.com"},
		{value{"text", "amzn1.adg.product.9f1c2d3e-0000-4a4a-8b8b-123456789abc"}, "an id that starts amzn1.adg.product."},
		{value{"text", "9f1c2d3e-0000-4a4a-8b8b-123456789abc"}, "a uuid"},
		{value{"number", "1798632000"}, "number of 10 digits"},
		{value{"number", "1798632000000"}, "number of 13 digits"},
	} {
		if got := r.safeValue(c.v); got != c.want {
			t.Errorf("safeValue(%q) = %q, want %q", c.v.text, got, c.want)
		}
	}
	for name, want := range map[string]string{
		"productLine":          "productLine",
		"amzn1.adg.product.12": "<a name that is not printed>",
		"id20261230":           "<a name that is not printed>",
	} {
		if got := safeKey(name); got != want {
			t.Errorf("safeKey(%q) = %q, want %q", name, got, want)
		}
	}
}

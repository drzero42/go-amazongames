package amazongames

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"
)

// entitlement is one of Amazon's records, with more in it than the client
// gives a name.
func entitlement(n int) string {
	return fmt.Sprintf(`{"id":"ent-%d","state":"LIVE","product":{"id":"amzn1.adg.product.%d","title":"Game %d","sku":"sku-%d"},"extra":{"n":%d}}`, n, n, n, n, n)
}

// page is one answer of the library service.
func page(nextToken string, ns ...int) string {
	records := make([]string, len(ns))
	for i, n := range ns {
		records[i] = entitlement(n)
	}
	doc := `{"entitlements":[` + strings.Join(records, ",") + `]`
	if nextToken != "" {
		doc += `,"nextToken":"` + nextToken + `"`
	}
	return doc + `}`
}

func TestTheLibraryOfAnAccountThatOwnsNothing(t *testing.T) {
	c, f := newFake(t, func(w http.ResponseWriter, _ received) { answer(w, http.StatusOK, `{"entitlements": []}`) })

	library, err := c.Library(context.Background(), testSignIn())
	if err != nil {
		t.Fatal(err)
	}

	if len(library) != 0 {
		t.Errorf("the library has %d entitlements, want none", len(library))
	}

	seen := f.seen()
	if len(seen) != 1 {
		t.Fatalf("%d requests were sent, want 1", len(seen))
	}
	r := seen[0]
	if r.Method != http.MethodPost || r.Path != "/api/distribution/entitlements" {
		t.Errorf("the request is %s %s", r.Method, r.Path)
	}
	for header, want := range map[string]string{
		"X-Amz-Target":     "com.amazon.animusdistributionservice.entitlement.AnimusEntitlementsService.GetEntitlements",
		"x-amzn-token":     "Atna|access-1",
		"User-Agent":       "com.amazon.agslauncher.win/3.0.9202.1",
		"Content-Type":     "application/json",
		"Content-Encoding": "amz-1.0",
	} {
		if got := r.Header.Get(header); got != want {
			t.Errorf("%s is %q, want %q", header, got, want)
		}
	}
	want := map[string]any{
		"Operation":       "GetEntitlements",
		"clientId":        "Sonic",
		"syncPoint":       nil,
		"nextToken":       nil,
		"maxResults":      float64(50),
		"productIdFilter": nil,
		"keyId":           "d5dc8b8b-86c8-4fc4-ae93-18c0def5314d",
		// The SHA-256 of testSignIn's serial, as sha256sum gives it.
		"hardwareHash": "3EB1BD439947EB762998E566CCC2E099C791118B2F40579CC4F7DA2B5061B7F9",
	}
	if got := r.json(t); !reflect.DeepEqual(got, want) {
		t.Errorf("the request asks\n%v\nwant\n%v", got, want)
	}
}

func TestTheLibraryIsEveryPage(t *testing.T) {
	c, f := newFake(t, func(w http.ResponseWriter, r received) {
		switch r.json(t)["nextToken"] {
		case nil:
			answer(w, http.StatusOK, page("token-2", 1, 2))
		case "token-2":
			answer(w, http.StatusOK, page("token-3", 3))
		case "token-3":
			answer(w, http.StatusOK, page("", 4))
		default:
			w.WriteHeader(http.StatusTeapot)
		}
	})

	library, err := c.Library(context.Background(), testSignIn())
	if err != nil {
		t.Fatal(err)
	}

	if len(library) != 4 {
		t.Fatalf("the library has %d entitlements, want 4", len(library))
	}
	for i, e := range library {
		n := i + 1
		if e.ID != fmt.Sprintf("ent-%d", n) || e.Product.ID != fmt.Sprintf("amzn1.adg.product.%d", n) || e.Product.Title != fmt.Sprintf("Game %d", n) {
			t.Errorf("entitlement %d is %q of product %q, %q", n, e.ID, e.Product.ID, e.Product.Title)
		}
		if string(e.Raw) != entitlement(n) {
			t.Errorf("entitlement %d's record is\n%s\nwant it as Amazon sent it\n%s", n, e.Raw, entitlement(n))
		}
	}
	seen := f.seen()
	if len(seen) != 3 {
		t.Fatalf("%d requests were sent, want 3", len(seen))
	}
	first, second := seen[0].json(t), seen[1].json(t)
	delete(first, "nextToken")
	delete(second, "nextToken")
	if !reflect.DeepEqual(first, second) {
		t.Errorf("a further page is not the same request with the token:\n%v\n%v", first, second)
	}
}

func TestTheLibraryUsesTheIdentityTheCallerChose(t *testing.T) {
	c, f := newFake(t, func(w http.ResponseWriter, _ received) { answer(w, http.StatusOK, page("")) },
		WithIdentity(Identity{LibraryUserAgent: "agent/2", KeyID: "key-2"}))

	if _, err := c.Library(context.Background(), testSignIn()); err != nil {
		t.Fatal(err)
	}

	r := f.seen()[0]
	if got := r.Header.Get("User-Agent"); got != "agent/2" {
		t.Errorf("User-Agent is %q", got)
	}
	if got := r.json(t)["keyId"]; got != "key-2" {
		t.Errorf("keyId is %v", got)
	}
}

func TestTheLibraryIsNotAskedForWithASignInThatCannotWork(t *testing.T) {
	expired := testSignIn()
	expired.ExpiresAt = testNow.Add(-time.Second)
	noExpiry := testSignIn()
	noExpiry.ExpiresAt = time.Time{}
	noToken := testSignIn()
	noToken.AccessToken = ""

	for name, s := range map[string]SignIn{
		"an access token that has run out": expired,
		"no expiry":                        noExpiry,
		"no access token":                  noToken,
		"no sign-in":                       {},
	} {
		t.Run(name, func(t *testing.T) {
			c, f := newFake(t, func(w http.ResponseWriter, _ received) { answer(w, http.StatusOK, page("", 1)) })

			library, err := c.Library(context.Background(), s)

			checkKind(t, err, ErrUnauthorized)
			if library != nil {
				t.Errorf("a library of %d entitlements came with the error", len(library))
			}
			if n := len(f.seen()); n != 0 {
				t.Errorf("%d requests were sent, want none", n)
			}
		})
	}
}

func TestTheLibraryNeedsTheDeviceSerial(t *testing.T) {
	c, f := newFake(t, func(w http.ResponseWriter, _ received) { answer(w, http.StatusOK, page("", 1)) })
	s := testSignIn()
	s.DeviceSerial = ""

	if _, err := c.Library(context.Background(), s); err == nil {
		t.Error("the library was read without a device serial")
	}
	if n := len(f.seen()); n != 0 {
		t.Errorf("%d requests were sent, want none", n)
	}
}

func TestALibraryAmazonRefuses(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   Sentinel
	}{
		{"an access token Amazon never issued", http.StatusUnauthorized, "<NotAuthorizedException/>", ErrUnauthorized},
		{"a 403", http.StatusForbidden, "", ErrUnauthorized},
		{"the access token of a signed-out device", http.StatusInternalServerError, "<InternalFailure/>", ErrUnexpectedAnswer},
		{"another key id", http.StatusBadRequest, `{"__type": "com.amazon.animusdistributionservice#InvalidKeyException"}`, ErrUnexpectedAnswer},
		{"a 204", http.StatusNoContent, "", ErrUnexpectedAnswer},
		{"a 404", http.StatusNotFound, "", ErrUnexpectedAnswer},
	} {
		for _, failing := range []int{1, 2} {
			t.Run(fmt.Sprintf("%s on page %d", tc.name, failing), func(t *testing.T) {
				c, f := newFake(t, nil)
				f.handle = func(w http.ResponseWriter, _ received) {
					if len(f.seen()) < failing {
						answer(w, http.StatusOK, page("token-2", 1, 2))
						return
					}
					// A refusal that is not JSON has no Content-Type.
					w.Header()["Content-Type"] = nil
					w.WriteHeader(tc.status)
					_, _ = w.Write([]byte(tc.body))
				}

				library, err := c.Library(context.Background(), testSignIn())

				checkKind(t, err, tc.want)
				if library != nil {
					t.Errorf("a library of %d entitlements came with the error", len(library))
				}
				if n := len(f.seen()); n != failing {
					t.Errorf("%d requests were sent, want %d", n, failing)
				}
			})
		}
	}
}

func TestARefusedLibrarySaysWhatAmazonSent(t *testing.T) {
	c, _ := newFake(t, func(w http.ResponseWriter, _ received) {
		answer(w, http.StatusBadRequest, `{"__type": "com.amazon.animusdistributionservice#InvalidKeyException"}`)
	})

	_, err := c.Library(context.Background(), testSignIn())

	answered, ok := errors.AsType[*Error](err)
	if !ok {
		t.Fatalf("the error is no *Error: %v", err)
	}
	if answered.Service != ServiceLibrary || answered.Status != http.StatusBadRequest ||
		answered.Code != "com.amazon.animusdistributionservice#InvalidKeyException" {
		t.Errorf("the error says %s answered %d %q", answered.Service, answered.Status, answered.Code)
	}
	if strings.Contains(err.Error(), "access-1") {
		t.Errorf("the error holds the access token: %v", err)
	}
}

func TestAPageThatCannotBeReadAsALibraryFailsTheCall(t *testing.T) {
	for name, body := range map[string]string{
		"a page that is not JSON":                  "<html></html>",
		"no entitlements list":                     `{}`,
		"an entitlements list that is null":        `{"entitlements":null}`,
		"entitlements that are no list":            `{"entitlements":{"id":"ent-1"}}`,
		"an entitlement that is no record":         `{"entitlements":["ent-1"]}`,
		"an entitlement without a product":         `{"entitlements":[{"id":"ent-1"}]}`,
		"an entitlement without a product id":      `{"entitlements":[{"id":"ent-1","product":{"title":"Game 1"}}]}`,
		"a next token that is no text":             `{"entitlements":[],"nextToken":7}`,
		"the next token that was just asked with":  page("token-2", 5),
		"a next token that is empty":               `{"entitlements":[],"nextToken":""}`,
		"an entitlement without an id":             `{"entitlements":[{"product":{"id":"amzn1.adg.product.1","title":"Game 1"}}]}`,
		"an error document in place of a library":  `{"__type":"com.amazon.coral.service#UnknownOperationException"}`,
		"a list, where a document is expected":     `[]`,
		"nothing at all":                           ``,
		"the answer of another service altogether": `{"request_id":"r-1","response":{"success":{}}}`,
	} {
		for _, failing := range []int{1, 2} {
			t.Run(fmt.Sprintf("%s on page %d", name, failing), func(t *testing.T) {
				c, f := newFake(t, nil)
				f.handle = func(w http.ResponseWriter, _ received) {
					if len(f.seen()) < failing {
						answer(w, http.StatusOK, page("token-2", 1, 2))
						return
					}
					answer(w, http.StatusOK, body)
				}

				library, err := c.Library(context.Background(), testSignIn())

				checkKind(t, err, ErrUnexpectedAnswer)
				if library != nil {
					t.Errorf("a library of %d entitlements came with the error", len(library))
				}
				if n := len(f.seen()); n > 3 {
					t.Errorf("%d requests were sent", n)
				}
			})
		}
	}
}

func TestTheLibraryDoesNotFollowNextTokensInACircle(t *testing.T) {
	c, f := newFake(t, func(w http.ResponseWriter, r received) {
		switch r.json(t)["nextToken"] {
		case nil, "token-b":
			answer(w, http.StatusOK, page("token-a", 1))
		default:
			answer(w, http.StatusOK, page("token-b", 2))
		}
	})

	library, err := c.Library(context.Background(), testSignIn())

	checkKind(t, err, ErrUnexpectedAnswer)
	if library != nil {
		t.Errorf("a library of %d entitlements came with the error", len(library))
	}
	if n := len(f.seen()); n != 3 {
		t.Errorf("%d requests were sent, want 3", n)
	}
}

func TestANextTokenThatIsNullEndsTheLibrary(t *testing.T) {
	c, _ := newFake(t, func(w http.ResponseWriter, _ received) {
		answer(w, http.StatusOK, `{"entitlements":[`+entitlement(1)+`],"nextToken":null}`)
	})

	library, err := c.Library(context.Background(), testSignIn())
	if err != nil {
		t.Fatal(err)
	}

	if len(library) != 1 {
		t.Errorf("the library has %d entitlements, want 1", len(library))
	}
}

func TestAnEntitlementKeepsItsRecordWhenStored(t *testing.T) {
	c, _ := newFake(t, func(w http.ResponseWriter, _ received) { answer(w, http.StatusOK, page("", 1)) })
	library, err := c.Library(context.Background(), testSignIn())
	if err != nil {
		t.Fatal(err)
	}

	stored, err := json.Marshal(library[0])
	if err != nil {
		t.Fatal(err)
	}

	if string(stored) != entitlement(1) {
		t.Errorf("an entitlement is stored as\n%s\nwant Amazon's record\n%s", stored, entitlement(1))
	}
	var back Entitlement
	if err := json.Unmarshal(stored, &back); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(back, library[0]) {
		t.Errorf("an entitlement read back differs from the one stored")
	}
}

func TestTheLibraryWaitsOutARateLimitOnAFurtherPage(t *testing.T) {
	limited := false
	c, f := newFake(t, nil)
	f.handle = func(w http.ResponseWriter, r received) {
		switch {
		case r.json(t)["nextToken"] == nil:
			answer(w, http.StatusOK, page("token-2", 1))
		case !limited:
			limited = true
			w.Header().Set("Retry-After", "3")
			w.WriteHeader(http.StatusTooManyRequests)
		default:
			answer(w, http.StatusOK, page("", 2))
		}
	}

	library, err := c.Library(context.Background(), testSignIn())
	if err != nil {
		t.Fatal(err)
	}

	if len(library) != 2 {
		t.Errorf("the library has %d entitlements, want 2", len(library))
	}
	if want := []time.Duration{3 * time.Second}; !reflect.DeepEqual(f.waited(), want) {
		t.Errorf("the client waited %v, want %v", f.waited(), want)
	}
}

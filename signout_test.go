package amazongames

import (
	"context"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"
)

const (
	signedOut    = `{"request_id":"r-1","response":{"success":{}}}`
	refusedToken = `{"request_id":"r-1","response":{"error":{"code":"InvalidToken","message":"One or more tokens are invalid."}}}`
)

func TestSigningOutDeregistersTheDevice(t *testing.T) {
	c, f := newFake(t, func(w http.ResponseWriter, _ received) { answer(w, http.StatusOK, signedOut) })

	if err := c.SignOut(context.Background(), testSignIn()); err != nil {
		t.Fatal(err)
	}

	seen := f.seen()
	if len(seen) != 1 {
		t.Fatalf("%d requests were sent, want 1", len(seen))
	}
	r := seen[0]
	if r.Method != http.MethodPost || r.Path != "/auth/deregister" {
		t.Errorf("the request is %s %s", r.Method, r.Path)
	}
	if got := r.Header.Get("Authorization"); got != "bearer Atna|access-1" {
		t.Errorf("Authorization is %q", got)
	}
	if got := r.Header.Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type is %q", got)
	}
	want := map[string]any{"requested_extensions": []any{"customer_info", "device_info"}}
	if got := r.json(t); !reflect.DeepEqual(got, want) {
		t.Errorf("the request is %v, want %v", got, want)
	}
}

func TestSigningOutWithAnAccessTokenAmazonRefuses(t *testing.T) {
	c, _ := newFake(t, func(w http.ResponseWriter, _ received) { answer(w, http.StatusBadRequest, refusedToken) })

	err := c.SignOut(context.Background(), testSignIn())

	checkKind(t, err, ErrUnauthorized)
	if strings.Contains(err.Error(), "access-1") {
		t.Errorf("the error holds the access token: %v", err)
	}
}

func TestSigningOutNeverRenews(t *testing.T) {
	for name, status := range map[string]int{"removed": http.StatusOK, "refused": http.StatusBadRequest} {
		t.Run(name, func(t *testing.T) {
			c, f := newFake(t, func(w http.ResponseWriter, _ received) {
				if status == http.StatusOK {
					answer(w, status, signedOut)
					return
				}
				answer(w, status, refusedToken)
			})
			// Its access token ran out long ago, by its own expiry.
			s := testSignIn()
			s.ExpiresAt = testNow.Add(-24 * time.Hour)

			_ = c.SignOut(context.Background(), s)

			seen := f.seen()
			if len(seen) != 1 || seen[0].Path != "/auth/deregister" {
				t.Errorf("signing out sent %d requests, want the one that deregisters", len(seen))
			}
		})
	}
}

func TestSigningOutWithoutAnAccessTokenIsNotSent(t *testing.T) {
	c, f := newFake(t, func(w http.ResponseWriter, _ received) { answer(w, http.StatusOK, signedOut) })

	err := c.SignOut(context.Background(), SignIn{})

	checkKind(t, err, ErrUnauthorized)
	if n := len(f.seen()); n != 0 {
		t.Errorf("%d requests were sent, want none", n)
	}
}

func TestSigningOutFailsOnAnAnswerItDoesNotExpect(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
	}{
		{"a 200 that does not say the device was removed", http.StatusOK, `{"request_id":"r-1"}`},
		{"a 200 that says something failed", http.StatusOK, `{"request_id":"r-1","response":{"error":{"code":"InvalidToken"}}}`},
		{"a page that is not JSON", http.StatusOK, "<html></html>"},
		{"a refusal of another kind", http.StatusBadRequest, `{"response":{"error":{"code":"InvalidValue","message":"m"}}}`},
		{"a 401", http.StatusUnauthorized, ""},
		{"a failure at Amazon", http.StatusInternalServerError, "<InternalFailure/>"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := newFake(t, func(w http.ResponseWriter, _ received) { answer(w, tc.status, tc.body) })

			err := c.SignOut(context.Background(), testSignIn())

			checkKind(t, err, ErrUnexpectedAnswer)
		})
	}
}

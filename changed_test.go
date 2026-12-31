package amazongames

import (
	"context"
	"net/http"
	"testing"
	"time"
)

func TestWhatChangedSinceADateIsAskedInSeconds(t *testing.T) {
	c, f := newFake(t, func(w http.ResponseWriter, _ received) { answer(w, http.StatusOK, page("", 7)) })
	// 1,800,000,000 seconds after the start of 1970, and a part of a second.
	since := time.Date(2027, 1, 15, 8, 0, 0, 900_000_000, time.UTC)

	changed, err := c.ChangedSince(context.Background(), testSignIn(), since)
	if err != nil {
		t.Fatal(err)
	}

	if len(changed) != 1 || changed[0].ID != "ent-7" || string(changed[0].Raw) != entitlement(7) {
		t.Errorf("what changed is %v, want Amazon's one record", changed)
	}
	seen := f.seen()
	if len(seen) != 1 {
		t.Fatalf("%d requests were sent, want 1", len(seen))
	}
	if got := seen[0].json(t)["syncPoint"]; got != float64(1_800_000_000) {
		t.Errorf("syncPoint is %v, want 1800000000", got)
	}
}

func TestWhatChangedIsEveryPageAskedWithTheSameDate(t *testing.T) {
	c, f := newFake(t, func(w http.ResponseWriter, r received) {
		switch r.json(t)["nextToken"] {
		case nil:
			answer(w, http.StatusOK, page("token-2", 1, 2))
		case "token-2":
			answer(w, http.StatusOK, page("", 3))
		default:
			w.WriteHeader(http.StatusTeapot)
		}
	})

	changed, err := c.ChangedSince(context.Background(), testSignIn(), time.Unix(1_800_000_000, 0))
	if err != nil {
		t.Fatal(err)
	}

	if len(changed) != 3 || changed[0].ID != "ent-1" || changed[2].ID != "ent-3" {
		t.Errorf("what changed is %d entitlements, want the 3 of both pages in Amazon's order", len(changed))
	}
	seen := f.seen()
	if len(seen) != 2 {
		t.Fatalf("%d requests were sent, want 2", len(seen))
	}
	if got := seen[1].json(t)["syncPoint"]; got != float64(1_800_000_000) {
		t.Errorf("the further page was asked with syncPoint %v, want 1800000000", got)
	}
}

func TestNothingChangedIsAnEmptyAnswer(t *testing.T) {
	c, _ := newFake(t, func(w http.ResponseWriter, _ received) { answer(w, http.StatusOK, `{"entitlements": []}`) })

	changed, err := c.ChangedSince(context.Background(), testSignIn(), time.Unix(1_800_000_000, 0))

	if err != nil || changed == nil || len(changed) != 0 {
		t.Errorf("got %v and the error %v, want an empty list and no error", changed, err)
	}
}

func TestWhatChangedIsNotPartOfAnAnswer(t *testing.T) {
	for name, refuse := range map[string]func(w http.ResponseWriter){
		"a page Amazon refuses": func(w http.ResponseWriter) {
			w.Header()["Content-Type"] = nil
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("<InternalFailure/>"))
		},
		"a page without a list":         func(w http.ResponseWriter) { answer(w, http.StatusOK, `{}`) },
		"the next token asked with":     func(w http.ResponseWriter) { answer(w, http.StatusOK, page("token-2", 3)) },
		"a next token that is empty":    func(w http.ResponseWriter) { answer(w, http.StatusOK, `{"entitlements":[],"nextToken":""}`) },
		"an entitlement without an id":  func(w http.ResponseWriter) { answer(w, http.StatusOK, `{"entitlements":[{"product":{"id":"p"}}]}`) },
		"an entitlement with no record": func(w http.ResponseWriter) { answer(w, http.StatusOK, `{"entitlements":["ent-1"]}`) },
	} {
		t.Run(name, func(t *testing.T) {
			c, f := newFake(t, nil)
			f.handle = func(w http.ResponseWriter, _ received) {
				if len(f.seen()) < 2 {
					answer(w, http.StatusOK, page("token-2", 1, 2))
					return
				}
				refuse(w)
			}

			changed, err := c.ChangedSince(context.Background(), testSignIn(), time.Unix(1_800_000_000, 0))

			checkKind(t, err, ErrUnexpectedAnswer)
			if changed != nil {
				t.Errorf("%d entitlements came with the error", len(changed))
			}
		})
	}
}

func TestWhatChangedWithAnAccessTokenAmazonDoesNotAccept(t *testing.T) {
	c, _ := newFake(t, func(w http.ResponseWriter, _ received) {
		w.Header()["Content-Type"] = nil
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte("<NotAuthorizedException/>"))
	})

	_, err := c.ChangedSince(context.Background(), testSignIn(), time.Unix(1_800_000_000, 0))

	checkKind(t, err, ErrUnauthorized)
}

func TestWhatChangedIsNotAskedForWithASignInThatCannotWork(t *testing.T) {
	expired := testSignIn()
	expired.ExpiresAt = testNow.Add(-time.Second)
	c, f := newFake(t, func(w http.ResponseWriter, _ received) { answer(w, http.StatusOK, page("", 1)) })

	changed, err := c.ChangedSince(context.Background(), expired, time.Unix(1_800_000_000, 0))

	checkKind(t, err, ErrUnauthorized)
	if changed != nil || len(f.seen()) != 0 {
		t.Errorf("%d entitlements came with the error, after %d requests", len(changed), len(f.seen()))
	}
}

// Amazon answers a date it takes for none with the whole library, which is
// not what changed.
func TestWhatChangedIsNotAskedForSinceADateAmazonTakesForNone(t *testing.T) {
	for name, since := range map[string]time.Time{
		"a time that was never set":     {},
		"the start of 1970":             time.Unix(0, 0),
		"before 1970":                   time.Date(1969, 7, 20, 0, 0, 0, 0, time.UTC),
		"a part of 1970's first second": time.Unix(0, 500_000_000),
	} {
		t.Run(name, func(t *testing.T) {
			c, f := newFake(t, func(w http.ResponseWriter, _ received) { answer(w, http.StatusOK, page("", 1)) })

			changed, err := c.ChangedSince(context.Background(), testSignIn(), since)

			if err == nil {
				t.Fatal("there is no error")
			}
			if changed != nil || len(f.seen()) != 0 {
				t.Errorf("%d entitlements came with the error, after %d requests", len(changed), len(f.seen()))
			}
		})
	}
}

func TestAnEntitlementTellsItsState(t *testing.T) {
	c, _ := newFake(t, func(w http.ResponseWriter, _ received) {
		answer(w, http.StatusOK, `{"entitlements":[{"id":"ent-1","state":"LIVE","product":{"id":"p-1","title":"Game 1"}},`+entitlement(2)+`]}`)
	})

	changed, err := c.ChangedSince(context.Background(), testSignIn(), time.Unix(1_800_000_000, 0))
	if err != nil {
		t.Fatal(err)
	}

	if changed[0].State != "LIVE" || changed[1].State != "" {
		t.Errorf("the states are %q and %q, want LIVE and none", changed[0].State, changed[1].State)
	}
}

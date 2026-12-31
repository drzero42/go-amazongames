package amazongames

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
)

// Entitlement is Amazon's record of one thing the account owns. The fields
// are those the client knows of; Raw is the whole record.
type Entitlement struct {
	ID string
	// State is "LIVE" on every entitlement Amazon has been seen to send. What
	// else it can be, and what that would mean, is not known.
	State   string
	Product Product
	// Raw is the record as Amazon sent it, for what the fields above leave
	// out. An Entitlement marshals to that record, which encoding/json
	// writes without its spaces, and unmarshals from one.
	Raw json.RawMessage
}

// Product is what an entitlement is for.
type Product struct {
	// ID is of the shape amzn1.adg.product.<uuid> for most products and a
	// bare uuid for some.
	ID    string `json:"id"`
	Title string `json:"title"`
}

// MarshalJSON gives Amazon's record back as it was sent.
func (e Entitlement) MarshalJSON() ([]byte, error) {
	if len(e.Raw) == 0 {
		return json.Marshal(entitlementFields{ID: e.ID, State: e.State, Product: e.Product})
	}
	return e.Raw, nil
}

// UnmarshalJSON reads one of Amazon's records and keeps it whole in Raw.
func (e *Entitlement) UnmarshalJSON(record []byte) error {
	var fields entitlementFields
	if err := json.Unmarshal(record, &fields); err != nil {
		return err
	}
	*e = Entitlement{ID: fields.ID, State: fields.State, Product: fields.Product, Raw: append(json.RawMessage(nil), record...)}
	return nil
}

// entitlementFields is what the client reads out of an entitlement's record.
type entitlementFields struct {
	ID      string  `json:"id"`
	State   string  `json:"state,omitempty"`
	Product Product `json:"product"`
}

// pageSize is how many entitlements one request asks for.
const pageSize = 50

// Library returns the library of the account s is signed in to: every
// entitlement, in the order Amazon gives them. It asks Amazon for page after
// page, and returns the whole library or an error, never part of one. An
// account that owns nothing has an empty library.
//
// It does not renew s. A sign-in whose access token has run out, by its own
// ExpiresAt, is not sent to Amazon: the call fails with an error that is
// [ErrUnauthorized], as it does when Amazon answers a page with a 401 or a
// 403. Renew the sign-in, or start with [Client.Fresh]. An answer that is
// anything but a page of a library fails the call with an error that is
// [ErrUnexpectedAnswer].
func (c *Client) Library(ctx context.Context, s SignIn) ([]Entitlement, error) {
	return c.entitlements(ctx, "read the library", s, nil)
}

// ChangedSince returns the entitlements of the account s is signed in to
// that Amazon lists as changed since a date, in the order Amazon gives them.
// Amazon is asked with the date in whole seconds. Like [Client.Library] it
// asks for page after page, and returns every page or an error, never part
// of an answer. When nothing changed, what it returns is empty.
//
// What it returns is not a library. Whether Amazon lists what the account no
// longer owns is not known, and no entitlement has been seen with another
// State than "LIVE": a caller that removes what is gone must still read the
// whole library. Amazon names no date to ask with next: the date is the
// caller's to choose.
//
// A date less than a second after the start of 1970 is not sent to Amazon:
// asked with 0, Amazon answers with the whole library, which is not what
// changed. A time.Time that was never set is such a date. A sign-in is
// refused and an answer is read as [Client.Library] does.
func (c *Client) ChangedSince(ctx context.Context, s SignIn, since time.Time) ([]Entitlement, error) {
	const name = "read what changed in the library"
	seconds := since.Unix()
	if seconds <= 0 {
		return nil, &notSentError{call: name, why: "the date is less than a second after the start of 1970"}
	}
	return c.entitlements(ctx, name, s, &seconds)
}

// entitlements asks the library service for every page of an answer: of the
// library when syncPoint is nil, and otherwise of what changed since that
// many seconds after the start of 1970.
func (c *Client) entitlements(ctx context.Context, name string, s SignIn, syncPoint *int64) ([]Entitlement, error) {
	switch {
	case s.AccessToken == "":
		return nil, &notSentError{call: name, why: "the sign-in has no access token", kind: ErrUnauthorized}
	case !s.ExpiresAt.After(c.now()):
		return nil, &notSentError{call: name, why: "the sign-in's access token has run out", kind: ErrUnauthorized}
	case s.DeviceSerial == "":
		return nil, &notSentError{call: name, why: "the sign-in has no device serial"}
	}
	hardwareHash := sha256.Sum256([]byte(s.DeviceSerial))

	all := []Entitlement{}
	var nextToken *string
	asked := map[string]bool{}
	for {
		r := request{
			service: ServiceLibrary,
			call:    name,
			url:     c.endpoints.Library + "/api/distribution/entitlements",
			header: http.Header{
				"X-Amz-Target":     {"com.amazon.animusdistributionservice.entitlement.AnimusEntitlementsService.GetEntitlements"},
				"x-amzn-token":     {s.AccessToken},
				"User-Agent":       {c.identity.LibraryUserAgent},
				"Content-Encoding": {"amz-1.0"},
			},
			body: map[string]any{
				"Operation":       "GetEntitlements",
				"clientId":        "Sonic",
				"syncPoint":       syncPoint,
				"nextToken":       nextToken,
				"maxResults":      pageSize,
				"productIdFilter": nil,
				"keyId":           c.identity.KeyID,
				"hardwareHash":    strings.ToUpper(hex.EncodeToString(hardwareHash[:])),
			},
			statuses: map[int]Sentinel{
				http.StatusUnauthorized: ErrUnauthorized,
				http.StatusForbidden:    ErrUnauthorized,
			},
		}
		body, err := c.send(ctx, r)
		if err != nil {
			return nil, err
		}
		// A list that is not there is told from one that is empty: only the
		// second is an answer with nothing in it.
		var page struct {
			Entitlements *[]Entitlement `json:"entitlements"`
			NextToken    *string        `json:"nextToken"`
		}
		if err := decode(r, body, &page); err != nil {
			return nil, err
		}
		if page.Entitlements == nil {
			return nil, unreadable(r, errors.New("it has no list of entitlements"))
		}
		for _, e := range *page.Entitlements {
			if e.ID == "" || e.Product.ID == "" {
				return nil, unreadable(r, errors.New("it has an entitlement without an id or without a product id"))
			}
		}
		all = append(all, *page.Entitlements...)

		// Only an answer without a next token is the last page. Amazon has
		// not been seen to send a token that is empty, or one that was asked
		// with before: neither is taken for the end of an answer or followed
		// for ever.
		if page.NextToken == nil {
			return all, nil
		}
		if *page.NextToken == "" || asked[*page.NextToken] {
			return nil, unreadable(r, errors.New("it names no further page that was not asked for already"))
		}
		asked[*page.NextToken] = true
		nextToken = page.NextToken
	}
}

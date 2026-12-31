package amazongames

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

// Entitlement is Amazon's record of one thing the account owns. The fields
// are those the client knows of; Raw is the whole record.
type Entitlement struct {
	ID      string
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
		return json.Marshal(entitlementFields{ID: e.ID, Product: e.Product})
	}
	return e.Raw, nil
}

// UnmarshalJSON reads one of Amazon's records and keeps it whole in Raw.
func (e *Entitlement) UnmarshalJSON(record []byte) error {
	var fields entitlementFields
	if err := json.Unmarshal(record, &fields); err != nil {
		return err
	}
	*e = Entitlement{ID: fields.ID, Product: fields.Product, Raw: append(json.RawMessage(nil), record...)}
	return nil
}

// entitlementFields is what the client reads out of an entitlement's record.
type entitlementFields struct {
	ID      string  `json:"id"`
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
	const name = "read the library"
	switch {
	case s.AccessToken == "":
		return nil, &notSentError{call: name, why: "the sign-in has no access token", kind: ErrUnauthorized}
	case !s.ExpiresAt.After(c.now()):
		return nil, &notSentError{call: name, why: "the sign-in's access token has run out", kind: ErrUnauthorized}
	case s.DeviceSerial == "":
		return nil, &notSentError{call: name, why: "the sign-in has no device serial"}
	}
	hardwareHash := sha256.Sum256([]byte(s.DeviceSerial))

	library := []Entitlement{}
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
				"syncPoint":       nil,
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
		// second is an account that owns nothing.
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
		library = append(library, *page.Entitlements...)

		// Only an answer without a next token is the last page. Amazon has
		// not been seen to send a token that is empty, or one that was asked
		// with before: neither is taken for the end of a library or followed
		// for ever.
		if page.NextToken == nil {
			return library, nil
		}
		if *page.NextToken == "" || asked[*page.NextToken] {
			return nil, unreadable(r, errors.New("it names no further page that was not asked for already"))
		}
		asked[*page.NextToken] = true
		nextToken = page.NextToken
	}
}

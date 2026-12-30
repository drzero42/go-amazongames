package amazongames

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode"
)

// PendingSignIn is what a caller keeps between starting to sign in and
// finishing it. It is a secret until then, and of no use after. It is not a
// sign-in: only [Client.SignIn] accepts it. It can be stored by marshalling
// it to JSON and read back by unmarshalling.
type PendingSignIn struct {
	// DeviceSerial is the serial number made up for the device that signing
	// in registers.
	DeviceSerial string `json:"device_serial"`
	// ClientID names the device and its type to Amazon.
	ClientID string `json:"client_id"`
	// CodeVerifier proves to Amazon that whoever finishes signing in also
	// started it.
	CodeVerifier string `json:"code_verifier"`
}

// String describes the pending sign-in without its values, so that printing
// one does not leak it.
func (p PendingSignIn) String() string {
	if p == (PendingSignIn{}) {
		return "no pending sign-in"
	}
	return "pending sign-in"
}

// GoString is [PendingSignIn.String]: %#v does not print the values either.
func (p PendingSignIn) GoString() string { return "amazongames.PendingSignIn{" + p.String() + "}" }

// SignIn is a player's sign-in: what Amazon answered when the device was
// registered, with the access token of the latest renewal. It is a secret:
// whoever holds it reads the player's account. The caller stores it and
// passes it to every call. It can be stored by marshalling it to JSON and
// read back by unmarshalling.
//
// The zero SignIn is no sign-in.
type SignIn struct {
	// AccessToken is sent with every call. It works until ExpiresAt.
	AccessToken string    `json:"access_token"`
	ExpiresAt   time.Time `json:"expires_at"`
	// RefreshToken renews the access token. Amazon does not say how long it
	// works.
	RefreshToken string `json:"refresh_token"`
	// DevicePrivateKey and ADPToken are a second kind of credential Amazon
	// gives the device. No call of this client uses it.
	DevicePrivateKey string `json:"device_private_key"`
	ADPToken         string `json:"adp_token"`

	// AccountID is the Amazon account's id, and UserID the same id as
	// Amazon gives it a second time.
	AccountID string `json:"account_id"`
	UserID    string `json:"user_id"`
	// Name and GivenName are the account holder's.
	Name      string `json:"name"`
	GivenName string `json:"given_name"`
	// HomeRegion is the account's region, in two letters.
	HomeRegion        string `json:"home_region"`
	AccountPool       string `json:"account_pool"`
	AgeClassification string `json:"age_classification"`

	// DeviceName is what Amazon calls the device the sign-in belongs to:
	// the name it was sent (see [WithDeviceName]) or one of its own.
	DeviceName string `json:"device_name"`
	// DeviceSerial and DeviceType are the device's, as Amazon gave them
	// back.
	DeviceSerial string `json:"device_serial"`
	DeviceType   string `json:"device_type"`
}

// String describes the sign-in without its tokens, the device's key or its
// serial, so that printing one does not leak it.
func (s SignIn) String() string {
	if s == (SignIn{}) {
		return "no sign-in"
	}
	return fmt.Sprintf("sign-in of %s on %q, access until %s", s.Name, s.DeviceName, s.ExpiresAt.Format(time.RFC3339))
}

// GoString is [SignIn.String]: %#v does not print the secrets either.
func (s SignIn) GoString() string { return "amazongames.SignIn{" + s.String() + "}" }

// StartSignIn starts signing a player in. It sends nothing to Amazon: it
// makes up the values of a new device and returns them with the address the
// player opens in a browser. The caller keeps pending until the player has
// signed in there.
//
// The browser then lands on Amazon's front page, at an address that holds
// the authorization code: [AuthorizationCode] reads it out of the address,
// and [Client.SignIn] finishes with it.
func (c *Client) StartSignIn() (pending PendingSignIn, address string) {
	serial := make([]byte, 16)
	verifier := make([]byte, 32)
	// Read never fails: it fills the bytes or ends the program.
	rand.Read(serial)
	rand.Read(verifier)

	pending.DeviceSerial = hex.EncodeToString(serial)
	pending.ClientID = hex.EncodeToString([]byte(pending.DeviceSerial + "#" + c.identity.DeviceType))
	pending.CodeVerifier = base64.RawURLEncoding.EncodeToString(verifier)

	challenge := sha256.Sum256([]byte(pending.CodeVerifier))
	q := url.Values{
		"openid.ns":                        {"http://specs.openid.net/auth/2.0"},
		"openid.claimed_id":                {"http://specs.openid.net/auth/2.0/identifier_select"},
		"openid.identity":                  {"http://specs.openid.net/auth/2.0/identifier_select"},
		"openid.mode":                      {"checkid_setup"},
		"openid.oa2.scope":                 {"device_auth_access"},
		"openid.ns.oa2":                    {"http://www.amazon.com/ap/ext/oauth/2"},
		"openid.oa2.response_type":         {"code"},
		"openid.oa2.code_challenge_method": {"S256"},
		"openid.oa2.client_id":             {"device:" + pending.ClientID},
		"openid.return_to":                 {c.endpoints.Web},
		"openid.assoc_handle":              {signInPage},
		"pageId":                           {signInPage},
		"openid.oa2.code_challenge":        {base64.RawURLEncoding.EncodeToString(challenge[:])},
	}
	return pending, c.endpoints.Web + "/ap/signin?" + q.Encode()
}

// signInPage names the Amazon Games app's sign-in page to Amazon.
const signInPage = "amzn_sonic_games_launcher"

// codeParameter is where the landing address holds the authorization code.
const codeParameter = "openid.oa2.authorization_code"

// errNoCode says nothing of what was pasted: it may hold a code.
var errNoCode = errors.New("amazongames: there is no authorization code in what was pasted")

// AuthorizationCode reads the authorization code out of what a player
// pasted after signing in: the address the browser landed on, or the code
// alone. It fails for text that holds neither.
func AuthorizationCode(pasted string) (string, error) {
	text := strings.TrimSpace(pasted)
	if strings.Contains(text, "://") || strings.ContainsAny(text, "?&=") {
		query := text
		if _, after, found := strings.Cut(text, "?"); found {
			query = after
		}
		query, _, _ = strings.Cut(query, "#")
		values, err := url.ParseQuery(query)
		if err != nil || values.Get(codeParameter) == "" {
			return "", errNoCode
		}
		return values.Get(codeParameter), nil
	}
	if text == "" || strings.ContainsFunc(text, unicode.IsSpace) {
		return "", errNoCode
	}
	return text, nil
}

// SignIn finishes signing in: it registers the pending sign-in's device on
// the player's Amazon account with the authorization code, and returns the
// sign-in for the caller to store. The device is named as [WithDeviceName]
// says. The client must have the device type the pending sign-in was started
// with.
//
// A code works once. One Amazon refuses, which includes one that has been
// used, fails with an error that is [ErrCodeRefused].
func (c *Client) SignIn(ctx context.Context, pending PendingSignIn, code string) (SignIn, error) {
	const name = "sign in"
	if pending.DeviceSerial == "" || pending.ClientID == "" || pending.CodeVerifier == "" {
		return SignIn{}, &notSentError{call: name, why: "the pending sign-in is not whole"}
	}
	if code == "" {
		return SignIn{}, &notSentError{call: name, why: "there is no authorization code", kind: ErrCodeRefused}
	}
	r := call{
		service: ServiceSignIn,
		name:    name,
		url:     c.endpoints.SignIn + "/auth/register",
		body: map[string]any{
			"auth_data": map[string]any{
				"authorization_code":        code,
				"client_domain":             "DeviceLegacy",
				"client_id":                 pending.ClientID,
				"code_algorithm":            "SHA-256",
				"code_verifier":             pending.CodeVerifier,
				"use_global_authentication": false,
			},
			"registration_data": map[string]any{
				"app_name":      c.identity.AppName,
				"app_version":   c.identity.AppVersion,
				"device_model":  c.identity.DeviceModel,
				"device_name":   c.deviceName,
				"device_serial": pending.DeviceSerial,
				"device_type":   c.identity.DeviceType,
				"domain":        "Device",
				"os_version":    c.identity.OSVersion,
			},
			"requested_extensions": []string{"customer_info", "device_info"},
			"requested_token_type": []string{"bearer", "mac_dms"},
			"user_context_map":     map[string]any{},
		},
		refusals: map[string]Sentinel{"InvalidValue": ErrCodeRefused},
	}
	body, err := c.send(ctx, r)
	if err != nil {
		return SignIn{}, err
	}

	var doc struct {
		Response struct {
			Success struct {
				Tokens struct {
					Bearer struct {
						AccessToken  string   `json:"access_token"`
						RefreshToken string   `json:"refresh_token"`
						ExpiresIn    *seconds `json:"expires_in"`
					} `json:"bearer"`
					MACDMS struct {
						DevicePrivateKey string `json:"device_private_key"`
						ADPToken         string `json:"adp_token"`
					} `json:"mac_dms"`
				} `json:"tokens"`
				CustomerID string `json:"customer_id"`
				Extensions struct {
					CustomerInfo struct {
						UserID      string `json:"user_id"`
						Name        string `json:"name"`
						GivenName   string `json:"given_name"`
						HomeRegion  string `json:"home_region"`
						AccountPool string `json:"account_pool"`
					} `json:"customer_info"`
					AgeClassification string `json:"age_classification"`
					DeviceInfo        struct {
						DeviceName   string `json:"device_name"`
						DeviceSerial string `json:"device_serial_number"`
						DeviceType   string `json:"device_type"`
					} `json:"device_info"`
				} `json:"extensions"`
			} `json:"success"`
		} `json:"response"`
	}
	if err := decode(r, body, &doc); err != nil {
		return SignIn{}, err
	}
	got := doc.Response.Success
	bearer := got.Tokens.Bearer
	expiresAt, err := c.expiry(r, bearer.AccessToken, bearer.ExpiresIn)
	if err != nil {
		return SignIn{}, err
	}
	if bearer.RefreshToken == "" {
		return SignIn{}, unreadable(r, errors.New("it has no refresh token"))
	}
	return SignIn{
		AccessToken:       bearer.AccessToken,
		ExpiresAt:         expiresAt,
		RefreshToken:      bearer.RefreshToken,
		DevicePrivateKey:  got.Tokens.MACDMS.DevicePrivateKey,
		ADPToken:          got.Tokens.MACDMS.ADPToken,
		AccountID:         got.CustomerID,
		UserID:            got.Extensions.CustomerInfo.UserID,
		Name:              got.Extensions.CustomerInfo.Name,
		GivenName:         got.Extensions.CustomerInfo.GivenName,
		HomeRegion:        got.Extensions.CustomerInfo.HomeRegion,
		AccountPool:       got.Extensions.CustomerInfo.AccountPool,
		AgeClassification: got.Extensions.AgeClassification,
		DeviceName:        got.Extensions.DeviceInfo.DeviceName,
		DeviceSerial:      got.Extensions.DeviceInfo.DeviceSerial,
		DeviceType:        got.Extensions.DeviceInfo.DeviceType,
	}, nil
}

// expiry returns when an access token Amazon just gave runs out, or fails
// when the answer has no access token or does not say how long it lives.
func (c *Client) expiry(r call, accessToken string, expiresIn *seconds) (time.Time, error) {
	if accessToken == "" {
		return time.Time{}, unreadable(r, errors.New("it has no access token"))
	}
	if expiresIn == nil || *expiresIn <= 0 {
		return time.Time{}, unreadable(r, errors.New("it does not say how long the access token lives"))
	}
	return c.now().Add(time.Duration(*expiresIn) * time.Second), nil
}

// Renew exchanges a sign-in's refresh token for a new access token and
// returns the sign-in with it, whole: store it before using it. Amazon gives
// no new refresh token, so the returned sign-in keeps the one it had.
//
// A refresh token Amazon no longer accepts, such as that of a device that
// was signed out, fails with an error that is [ErrSignInAgain], and so does
// a sign-in without one, which is not sent to Amazon.
func (c *Client) Renew(ctx context.Context, s SignIn) (SignIn, error) {
	const name = "renew the sign-in"
	if s.RefreshToken == "" {
		return SignIn{}, &notSentError{call: name, why: "the sign-in has no refresh token", kind: ErrSignInAgain}
	}
	r := call{
		service: ServiceSignIn,
		name:    name,
		url:     c.endpoints.SignIn + "/auth/token",
		body: map[string]any{
			"source_token":         s.RefreshToken,
			"source_token_type":    "refresh_token",
			"requested_token_type": "access_token",
			"app_name":             c.identity.AppName,
			"app_version":          c.identity.AppVersion,
		},
		refusals: map[string]Sentinel{"InvalidValue": ErrSignInAgain},
	}
	body, err := c.send(ctx, r)
	if err != nil {
		return SignIn{}, err
	}
	var doc struct {
		AccessToken string   `json:"access_token"`
		ExpiresIn   *seconds `json:"expires_in"`
	}
	if err := decode(r, body, &doc); err != nil {
		return SignIn{}, err
	}
	expiresAt, err := c.expiry(r, doc.AccessToken, doc.ExpiresIn)
	if err != nil {
		return SignIn{}, err
	}
	s.AccessToken = doc.AccessToken
	s.ExpiresAt = expiresAt
	return s, nil
}

// Fresh returns a sign-in whose access token is good for a while yet: s
// itself, or s renewed when its access token has run out or is about to
// (see [WithFreshMargin]). renewed says which. A caller stores the sign-in
// when renewed is true, before going on. When renewing fails, s is returned
// as it was, with the error.
func (c *Client) Fresh(ctx context.Context, s SignIn) (fresh SignIn, renewed bool, err error) {
	if s.ExpiresAt.After(c.now().Add(c.freshMargin)) {
		return s, false, nil
	}
	fresh, err = c.Renew(ctx, s)
	if err != nil {
		return s, false, err
	}
	return fresh, true, nil
}

package amazongames

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"
)

// refusedAnswers are what the description says the sign-in service refuses
// with.
const (
	refusedCode = `{"request_id":"r-1","response":{"error":{"code":"InvalidValue",
		"message":"One or more provided values are invalid.","index":"opaque"}}}`
	refusedRefreshToken = `{"error":"InvalidValue",
		"error_description":"The request has an invalid parameter : source_token","error_index":"opaque",
		"request_id":"r-1","response":{"error":{"code":"InvalidValue",
		"message":"The request has an invalid parameter : source_token","index":"opaque"}}}`
)

// registered is the answer to registering a device, as the description
// states it, for a device Amazon was sent no name for.
func registered(deviceName string) map[string]any {
	return map[string]any{
		"request_id": "r-1",
		"response": map[string]any{"success": map[string]any{
			"tokens": map[string]any{
				"bearer": map[string]any{
					"access_token":  "Atna|access-1",
					"refresh_token": "Atnr|refresh-1",
					"expires_in":    "3600",
				},
				"mac_dms": map[string]any{
					"device_private_key": "-----BEGIN PRIVATE KEY-----key-1",
					"adp_token":          "{enc:adp-1}",
				},
			},
			"customer_id": "amzn1.account.TEST",
			"extensions": map[string]any{
				"customer_info": map[string]any{
					"user_id":      "amzn1.account.TEST",
					"name":         "Player One",
					"given_name":   "Player",
					"home_region":  "NA",
					"account_pool": "Amazon",
				},
				"age_classification": "ADULT",
				"device_info": map[string]any{
					"device_name":          deviceName,
					"device_serial_number": "0123456789abcdef0123456789abcdef",
					"device_type":          "A2UMVHOX7UP4V7",
				},
			},
		}},
	}
}

func testPending() PendingSignIn {
	return PendingSignIn{
		DeviceSerial: "0123456789abcdef0123456789abcdef",
		ClientID:     hex.EncodeToString([]byte("0123456789abcdef0123456789abcdef#A2UMVHOX7UP4V7")),
		CodeVerifier: "verifier-1",
	}
}

func TestStartingToSignInSendsNothingAndGivesTheAddress(t *testing.T) {
	c, f := newFake(t, func(w http.ResponseWriter, _ received) { w.WriteHeader(http.StatusTeapot) })

	pending, address := c.StartSignIn()

	if n := len(f.seen()); n != 0 {
		t.Errorf("starting to sign in sent %d requests, want none", n)
	}
	if !regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(pending.DeviceSerial) {
		t.Errorf("the serial is not 32 hexadecimal characters")
	}
	if want := hex.EncodeToString([]byte(pending.DeviceSerial + "#A2UMVHOX7UP4V7")); pending.ClientID != want {
		t.Errorf("the client id is not the hexadecimal of <serial>#<device type>")
	}
	verifier, err := base64.RawURLEncoding.DecodeString(pending.CodeVerifier)
	if err != nil || len(verifier) != 32 {
		t.Errorf("the verifier is not 32 bytes in base64url without padding")
	}
	challenge := sha256.Sum256([]byte(pending.CodeVerifier))

	u, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	if got := u.Scheme + "://" + u.Host + u.Path; got != "https://www.amazon.com/ap/signin" {
		t.Errorf("the address is at %s", got)
	}
	want := url.Values{
		"openid.ns":                        {"http://specs.openid.net/auth/2.0"},
		"openid.claimed_id":                {"http://specs.openid.net/auth/2.0/identifier_select"},
		"openid.identity":                  {"http://specs.openid.net/auth/2.0/identifier_select"},
		"openid.mode":                      {"checkid_setup"},
		"openid.oa2.scope":                 {"device_auth_access"},
		"openid.ns.oa2":                    {"http://www.amazon.com/ap/ext/oauth/2"},
		"openid.oa2.response_type":         {"code"},
		"openid.oa2.code_challenge_method": {"S256"},
		"openid.oa2.client_id":             {"device:" + pending.ClientID},
		"openid.return_to":                 {"https://www.amazon.com"},
		"openid.assoc_handle":              {"amzn_sonic_games_launcher"},
		"pageId":                           {"amzn_sonic_games_launcher"},
		"openid.oa2.code_challenge":        {base64.RawURLEncoding.EncodeToString(challenge[:])},
	}
	if got := u.Query(); !reflect.DeepEqual(got, want) {
		t.Errorf("the address asks\n%v\nwant\n%v", got, want)
	}
}

func TestStartingToSignInMakesUpNewValuesEachTime(t *testing.T) {
	c, _ := newFake(t, func(http.ResponseWriter, received) {})

	a, _ := c.StartSignIn()
	b, _ := c.StartSignIn()

	if a.DeviceSerial == b.DeviceSerial {
		t.Error("two pending sign-ins have the same serial")
	}
	if a.CodeVerifier == b.CodeVerifier {
		t.Error("two pending sign-ins have the same verifier")
	}
}

func TestAPendingSignInStoresAsJSON(t *testing.T) {
	c, _ := newFake(t, func(http.ResponseWriter, received) {})
	pending, _ := c.StartSignIn()

	stored, err := json.Marshal(pending)
	if err != nil {
		t.Fatal(err)
	}
	var back PendingSignIn
	if err := json.Unmarshal(stored, &back); err != nil {
		t.Fatal(err)
	}
	if back != pending {
		t.Error("a pending sign-in read back from JSON differs from the one stored")
	}
}

func TestAuthorizationCode(t *testing.T) {
	for _, tc := range []struct {
		name, pasted, want string
	}{
		{"the landing address", "https://www.amazon.com/?openid.assoc_handle=amzn_sonic_games_launcher&openid.oa2.authorization_code=ANcode-1&openid.mode=id_res", "ANcode-1"},
		{"the landing address with space around it", "  https://www.amazon.com/?openid.oa2.authorization_code=ANcode-1\n", "ANcode-1"},
		{"the query alone", "openid.mode=id_res&openid.oa2.authorization_code=ANcode-1", "ANcode-1"},
		{"an address with something unreadable beside the code", "https://www.amazon.com/?x=%zz&a=1;b=2&openid.oa2.authorization_code=ANcode-1#top", "ANcode-1"},
		{"an escaped code", "https://www.amazon.com/?openid.oa2.authorization_code=AN%2Fcode%3D1", "AN/code=1"},
		{"a bare code", "ANcode-1", "ANcode-1"},
		{"a bare code with an equals sign", "ANcode-1==", "ANcode-1=="},
		{"a bare code with space around it", " ANcode-1\n", "ANcode-1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := AuthorizationCode(tc.pasted)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("the code is %q, want %q", got, tc.want)
			}
		})
	}
}

func TestAuthorizationCodeRefusesTextHoldingNoCode(t *testing.T) {
	for _, tc := range []struct{ name, pasted string }{
		{"nothing", ""},
		{"only space", "  \n"},
		{"an address without the code", "https://www.amazon.com/?openid.mode=id_res"},
		{"an address with an empty code", "https://www.amazon.com/?openid.oa2.authorization_code="},
		{"the sign-in address itself", "https://www.amazon.com/ap/signin?openid.oa2.response_type=code"},
		{"several words", "I could not sign in"},
		{"an address whose code holds a line break", "https://www.amazon.com/?openid.oa2.authorization_code=AN%0Acode"},
		{"an address whose code cannot be read", "https://www.amazon.com/?openid.oa2.authorization_code=AN%zz"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := AuthorizationCode(tc.pasted)
			if err == nil {
				t.Fatalf("read the code %q out of it", got)
			}
			checkKind(t, err, ErrNoCode)
			if tc.pasted != "" && strings.TrimSpace(tc.pasted) != "" && strings.Contains(err.Error(), strings.TrimSpace(tc.pasted)) {
				t.Errorf("the error repeats what was pasted: %v", err)
			}
		})
	}
}

func TestSigningInRegistersTheDevice(t *testing.T) {
	c, f := newFake(t, func(w http.ResponseWriter, _ received) {
		answer(w, http.StatusOK, registered("Player's Amazon Games"))
	})

	got, err := c.SignIn(context.Background(), testPending(), "ANcode-1")
	if err != nil {
		t.Fatal(err)
	}

	if want := testSignIn(); got != want {
		t.Errorf("the sign-in is\n%#v\nwant\n%#v", signInFields(got), signInFields(want))
	}

	seen := f.seen()
	if len(seen) != 1 {
		t.Fatalf("signing in sent %d requests, want 1", len(seen))
	}
	r := seen[0]
	if r.Method != http.MethodPost || r.Path != "/auth/register" {
		t.Errorf("the request is %s %s", r.Method, r.Path)
	}
	if ct := r.Header.Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type is %q", ct)
	}
	want := map[string]any{
		"auth_data": map[string]any{
			"authorization_code":        "ANcode-1",
			"client_domain":             "DeviceLegacy",
			"client_id":                 testPending().ClientID,
			"code_algorithm":            "SHA-256",
			"code_verifier":             "verifier-1",
			"use_global_authentication": false,
		},
		"registration_data": map[string]any{
			"app_name":      "AGSLauncher for Windows",
			"app_version":   "1.0.0",
			"device_model":  "Windows",
			"device_name":   nil,
			"device_serial": "0123456789abcdef0123456789abcdef",
			"device_type":   "A2UMVHOX7UP4V7",
			"domain":        "Device",
			"os_version":    "10.0.19044.0",
		},
		"requested_extensions": []any{"customer_info", "device_info"},
		"requested_token_type": []any{"bearer", "mac_dms"},
		"user_context_map":     map[string]any{},
	}
	if got := r.json(t); !reflect.DeepEqual(got, want) {
		t.Errorf("the registration is\n%v\nwant\n%v", got, want)
	}
}

// signInFields is a sign-in as a plain map, for a test to print: a SignIn
// itself prints without its secrets.
func signInFields(s SignIn) map[string]any {
	b, _ := json.Marshal(s)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	return m
}

func TestSigningInSendsTheDeviceNameTheCallerChose(t *testing.T) {
	c, f := newFake(t, func(w http.ResponseWriter, _ received) {
		answer(w, http.StatusOK, registered("The living room"))
	}, WithDeviceName("The living room"))

	got, err := c.SignIn(context.Background(), testPending(), "ANcode-1")
	if err != nil {
		t.Fatal(err)
	}

	sent := f.seen()[0].json(t)["registration_data"].(map[string]any)["device_name"]
	if sent != "The living room" {
		t.Errorf("the registration names the device %v", sent)
	}
	if got.DeviceName != "The living room" {
		t.Errorf("the sign-in's device is named %q", got.DeviceName)
	}
}

func TestSigningInPresentsTheIdentityTheCallerChose(t *testing.T) {
	c, f := newFake(t, func(w http.ResponseWriter, _ received) {
		answer(w, http.StatusOK, registered("Player's Amazon Games"))
	}, WithIdentity(Identity{DeviceType: "DEVICETYPE2", AppVersion: "2.0.0"}))

	pending, address := c.StartSignIn()
	if want := hex.EncodeToString([]byte(pending.DeviceSerial + "#DEVICETYPE2")); pending.ClientID != want {
		t.Errorf("the client id is not made with the caller's device type")
	}
	if !strings.Contains(address, "device%3A"+pending.ClientID) {
		t.Errorf("the address does not carry the client id")
	}
	if _, err := c.SignIn(context.Background(), pending, "ANcode-1"); err != nil {
		t.Fatal(err)
	}

	reg := f.seen()[0].json(t)["registration_data"].(map[string]any)
	for field, want := range map[string]string{
		"device_type": "DEVICETYPE2",
		"app_version": "2.0.0",
		"app_name":    "AGSLauncher for Windows",
	} {
		if reg[field] != want {
			t.Errorf("the registration's %s is %v, want %q", field, reg[field], want)
		}
	}
}

func TestSigningInWithACodeAmazonRefuses(t *testing.T) {
	c, _ := newFake(t, func(w http.ResponseWriter, _ received) {
		answer(w, http.StatusBadRequest, refusedCode)
	})

	_, err := c.SignIn(context.Background(), testPending(), "ANcode-used")

	checkKind(t, err, ErrCodeRefused)
	if strings.Contains(err.Error(), "ANcode-used") || strings.Contains(err.Error(), "verifier-1") {
		t.Errorf("the error holds a secret: %v", err)
	}
}

func TestSigningInFailsOnAnAnswerItCannotRead(t *testing.T) {
	noTokens := registered("x")
	delete(noTokens["response"].(map[string]any)["success"].(map[string]any), "tokens")
	oddExpiry := registered("x")
	oddExpiry["response"].(map[string]any)["success"].(map[string]any)["tokens"].(map[string]any)["bearer"].(map[string]any)["expires_in"] = "soon"

	for _, tc := range []struct {
		name   string
		status int
		body   any
	}{
		{"a page that is not JSON", http.StatusOK, "<html>Sign in</html>"},
		{"a success without tokens", http.StatusOK, noTokens},
		{"an expiry that is no number", http.StatusOK, oddExpiry},
		{"a refusal of another kind", http.StatusBadRequest, `{"response":{"error":{"code":"MissingValue","message":"m"}}}`},
		{"a failure at Amazon", http.StatusInternalServerError, "<InternalFailure/>"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := newFake(t, func(w http.ResponseWriter, _ received) { answer(w, tc.status, tc.body) })

			_, err := c.SignIn(context.Background(), testPending(), "ANcode-1")

			checkKind(t, err, ErrUnexpectedAnswer)
		})
	}
}

func TestSigningInNeedsAPendingSignInAndACode(t *testing.T) {
	c, f := newFake(t, func(w http.ResponseWriter, _ received) { answer(w, http.StatusOK, registered("x")) })

	if _, err := c.SignIn(context.Background(), PendingSignIn{}, "ANcode-1"); err == nil {
		t.Error("signing in without a pending sign-in did not fail")
	}
	if _, err := c.SignIn(context.Background(), testPending(), ""); err == nil {
		t.Error("signing in without a code did not fail")
	}
	if n := len(f.seen()); n != 0 {
		t.Errorf("%d requests were sent, want none", n)
	}
}

func TestRenewingGivesAWholeSignInBack(t *testing.T) {
	c, f := newFake(t, func(w http.ResponseWriter, _ received) {
		answer(w, http.StatusOK, map[string]any{
			"access_token": "Atna|access-2",
			"expires_in":   3600,
			"token_type":   "bearer",
			"response": map[string]any{
				"token": "Atna|access-2", "token_expires_in": "3600", "token_type": "bearer_token",
			},
			"age_classification": map[string]any{"age_classification": "CHILD"},
			"request_id":         "r-2",
		})
	})
	old := testSignIn()
	old.ExpiresAt = testNow.Add(-time.Minute)

	got, err := c.Renew(context.Background(), old)
	if err != nil {
		t.Fatal(err)
	}

	want := testSignIn()
	want.AccessToken = "Atna|access-2"
	want.ExpiresAt = testNow.Add(time.Hour)
	want.AgeClassification = "CHILD"
	if got != want {
		t.Errorf("the renewed sign-in is\n%v\nwant\n%v", signInFields(got), signInFields(want))
	}

	r := f.seen()[0]
	if r.Method != http.MethodPost || r.Path != "/auth/token" {
		t.Errorf("the request is %s %s", r.Method, r.Path)
	}
	if ct := r.Header.Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type is %q", ct)
	}
	wantBody := map[string]any{
		"source_token":         "Atnr|refresh-1",
		"source_token_type":    "refresh_token",
		"requested_token_type": "access_token",
		"app_name":             "AGSLauncher for Windows",
		"app_version":          "1.0.0",
	}
	if got := r.json(t); !reflect.DeepEqual(got, wantBody) {
		t.Errorf("the renewal is\n%v\nwant\n%v", got, wantBody)
	}
}

func TestRenewingWithARefreshTokenAmazonRefuses(t *testing.T) {
	c, _ := newFake(t, func(w http.ResponseWriter, _ received) {
		answer(w, http.StatusBadRequest, refusedRefreshToken)
	})

	_, err := c.Renew(context.Background(), testSignIn())

	checkKind(t, err, ErrSignInAgain)
	if strings.Contains(err.Error(), "refresh-1") {
		t.Errorf("the error holds the refresh token: %v", err)
	}
}

func TestRenewingASignInWithoutARefreshTokenIsNotSent(t *testing.T) {
	c, f := newFake(t, func(w http.ResponseWriter, _ received) { w.WriteHeader(http.StatusTeapot) })

	_, err := c.Renew(context.Background(), SignIn{})

	checkKind(t, err, ErrSignInAgain)
	if n := len(f.seen()); n != 0 {
		t.Errorf("%d requests were sent, want none", n)
	}
}

func TestRenewingFailsOnAnAnswerItCannotRead(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
	}{
		{"a page that is not JSON", http.StatusOK, "<html></html>"},
		{"a success without an access token", http.StatusOK, `{"expires_in":3600}`},
		{"a success without an expiry", http.StatusOK, `{"access_token":"Atna|access-2"}`},
		{"a refusal of another kind", http.StatusBadRequest, `{"error":"MissingValue","error_description":"m"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := newFake(t, func(w http.ResponseWriter, _ received) { answer(w, tc.status, tc.body) })

			_, err := c.Renew(context.Background(), testSignIn())

			checkKind(t, err, ErrUnexpectedAnswer)
			if strings.Contains(err.Error(), "access-2") {
				t.Errorf("the error holds the access token: %v", err)
			}
		})
	}
}

func TestFreshRenewsOnlyASignInAboutToRunOut(t *testing.T) {
	for _, tc := range []struct {
		name    string
		left    time.Duration
		opts    []Option
		renewed bool
	}{
		{"good for most of an hour", 50 * time.Minute, nil, false},
		{"within the margin", 4 * time.Minute, nil, true},
		{"run out", -time.Minute, nil, true},
		{"within a margin the caller chose", 20 * time.Minute, []Option{WithFreshMargin(30 * time.Minute)}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, f := newFake(t, func(w http.ResponseWriter, _ received) {
				answer(w, http.StatusOK, `{"access_token":"Atna|access-2","expires_in":3600}`)
			}, tc.opts...)
			s := testSignIn()
			s.ExpiresAt = testNow.Add(tc.left)

			got, renewed, err := c.Fresh(context.Background(), s)
			if err != nil {
				t.Fatal(err)
			}

			if renewed != tc.renewed {
				t.Errorf("renewed = %v, want %v", renewed, tc.renewed)
			}
			wantToken, wantRequests := "Atna|access-1", 0
			if tc.renewed {
				wantToken, wantRequests = "Atna|access-2", 1
			}
			if got.AccessToken != wantToken {
				t.Errorf("the access token is %q, want %q", got.AccessToken, wantToken)
			}
			if n := len(f.seen()); n != wantRequests {
				t.Errorf("%d requests were sent, want %d", n, wantRequests)
			}
		})
	}
}

func TestFreshReturnsTheSignInItWasGivenWhenRenewingFails(t *testing.T) {
	c, _ := newFake(t, func(w http.ResponseWriter, _ received) {
		answer(w, http.StatusBadRequest, refusedRefreshToken)
	})
	s := testSignIn()
	s.ExpiresAt = testNow.Add(-time.Minute)

	got, renewed, err := c.Fresh(context.Background(), s)

	checkKind(t, err, ErrSignInAgain)
	if renewed || got != s {
		t.Error("a failed renewal did not give back the sign-in as it was")
	}
}

func TestASignInStoresAsJSON(t *testing.T) {
	stored, err := json.Marshal(testSignIn())
	if err != nil {
		t.Fatal(err)
	}
	var back SignIn
	if err := json.Unmarshal(stored, &back); err != nil {
		t.Fatal(err)
	}
	if back != testSignIn() {
		t.Error("a sign-in read back from JSON differs from the one stored")
	}
}

func TestPrintingShowsNoSecret(t *testing.T) {
	s := testSignIn()
	p := testPending()
	secrets := []string{
		"access-1", "refresh-1", "key-1", "adp-1", s.DeviceSerial, p.ClientID, p.CodeVerifier,
	}
	holder := struct {
		SignIn  SignIn
		Pending *PendingSignIn
	}{s, &p}
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%d", "%x"} {
		for name, v := range map[string]any{
			"a sign-in": s, "a pointer to a sign-in": &s,
			"a pending sign-in": p, "a pointer to a pending sign-in": &p,
			"a struct holding both": holder,
		} {
			printed := fmt.Sprintf(verb, v)
			for _, secret := range secrets {
				if strings.Contains(printed, secret) {
					t.Errorf("%s printed with %s shows %q: %s", name, verb, secret, printed)
				}
			}
		}
	}
	var logged strings.Builder
	slog.New(slog.NewJSONHandler(&logged, nil)).Info("signed in", "signIn", s, "pending", p)
	for _, secret := range secrets {
		if strings.Contains(logged.String(), secret) {
			t.Errorf("logging shows %q: %s", secret, logged.String())
		}
	}
	if printed := fmt.Sprintf("%#v", s); !strings.HasPrefix(printed, "amazongames.SignIn{") {
		t.Errorf("%%#v does not name the type: %s", printed)
	}
	if printed := fmt.Sprint(s); !strings.Contains(printed, "Player One") {
		t.Errorf("a printed sign-in does not say whose it is: %s", printed)
	}
}

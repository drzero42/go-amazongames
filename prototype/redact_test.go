package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestRedactHidesSecretsAndKeepsShape(t *testing.T) {
	const doc = `{"response":{"success":{
		"tokens":{"bearer":{"access_token":"Atna|SECRETACCESS","refresh_token":"Atnr|SECRETREFRESH","expires_in":"3600"},
			"mac_dms":{"device_private_key":"PRIVATEKEY","adp_token":"ADPTOKEN"}},
		"extensions":{"customer_info":{"user_id":"amzn1.account.WHO","name":"Jo Player","given_name":"Jo","home_region":"NA","surprise":"jo@example.com"},
			"device_info":{"device_name":"Jo's 2nd AGSLauncher for Windows","device_serial_number":"0123456789abcdef","device_type":"A2UMVHOX7UP4V7"}}}},
		"nextToken":"PAGE2","cookies":[{"Name":"session","Value":"COOKIEVALUE"}],"entitlements":[],"message":"fine"}`
	var v any
	if err := json.Unmarshal([]byte(doc), &v); err != nil {
		t.Fatal(err)
	}
	secrets := []secret{{"Jo", "given name"}, {"", "empty"}}
	out, err := json.Marshal(redact(v, "", false, secrets))
	if err != nil {
		t.Fatal(err)
	}
	got := string(out)
	for _, leaked := range []string{"SECRETACCESS", "SECRETREFRESH", "PRIVATEKEY", "ADPTOKEN", "amzn1.account.WHO", "Jo Player", "Player", "jo@example.com", "0123456789abcdef", "PAGE2", "COOKIEVALUE", "\"NA\"", "Jo's"} {
		if strings.Contains(got, leaked) {
			t.Errorf("%q is printed: %s", leaked, got)
		}
	}
	for _, kept := range []string{`"expires_in":"3600"`, `"device_type":"A2UMVHOX7UP4V7"`, `"entitlements":[]`, `"message":"fine"`, `\u003cgiven name\u003e's 2nd AGSLauncher for Windows`} {
		if !strings.Contains(got, kept) {
			t.Errorf("%q is missing: %s", kept, got)
		}
	}
}

func TestRedactTextReplacesKnownSecrets(t *testing.T) {
	got := redactText("token Atna|abc was refused", []secret{{"Atna|abc", "access token"}})
	if got != "token <access token> was refused" {
		t.Errorf("got %q", got)
	}
}

func TestExtractCode(t *testing.T) {
	cases := []struct{ in, want string }{
		{"https://www.amazon.com/?openid.oa2.authorization_code=ABC123&openid.mode=id_res", "ABC123"},
		{"  ABC123\n", "ABC123"},
	}
	for _, c := range cases {
		got, _, err := extractCode(c.in)
		if err != nil || got != c.want {
			t.Errorf("extractCode(%q) = %q, %v; want %q", c.in, got, err, c.want)
		}
	}
	for _, in := range []string{"", "https://www.amazon.com/?openid.mode=cancel", "two words"} {
		if got, _, err := extractCode(in); err == nil {
			t.Errorf("extractCode(%q) = %q, want an error", in, got)
		}
	}
}

func TestStartingValues(t *testing.T) {
	// The challenge of RFC 7636's example verifier.
	if got := challenge("dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"); got != "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM" {
		t.Errorf("challenge = %q", got)
	}
	if got := clientID("ab"); got != "6162234132554d56484f58375550345637" {
		t.Errorf("clientID = %q", got)
	}
	if got := hardwareHash("ab"); got != "FB8E20FC2E4C3F248C60C39BD652F3C1347298BB977B8B4D5903B85055620603" {
		t.Errorf("hardwareHash = %q", got)
	}
}

func TestMadeUpKeepsLengthAndDiffers(t *testing.T) {
	real := "Atna|0123456789012345678901234567890123456789"
	got := madeUp(real)
	if len(got) != len(real) || got == real || !strings.HasPrefix(got, "Atna|") {
		t.Errorf("madeUp = %q", got)
	}
}

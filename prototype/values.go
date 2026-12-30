package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
)

// The identity the description gives, each value replaceable from the command line.
type identity struct {
	DeviceType, AppName, AppVersion, DeviceModel, OSVersion string
	LibraryUserAgent, KeyID                                 string
}

func defaultIdentity() identity {
	return identity{
		DeviceType:       deviceType,
		AppName:          "AGSLauncher for Windows",
		AppVersion:       "1.0.0",
		DeviceModel:      "Windows",
		OSVersion:        "10.0.19044.0",
		LibraryUserAgent: "com.amazon.agslauncher.win/3.0.9202.1",
		KeyID:            "d5dc8b8b-86c8-4fc4-ae93-18c0def5314d",
	}
}

const deviceType = "A2UMVHOX7UP4V7"

func randomBytes(n int) []byte {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return b
}

func newSerial() string   { return hex.EncodeToString(randomBytes(16)) }
func newVerifier() string { return base64.RawURLEncoding.EncodeToString(randomBytes(32)) }

func clientID(serial string) string {
	return hex.EncodeToString([]byte(serial + "#" + deviceType))
}

func challenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func hardwareHash(serial string) string {
	sum := sha256.Sum256([]byte(serial))
	return strings.ToUpper(hex.EncodeToString(sum[:]))
}

// signInAddress is the address the player opens, on the given Amazon site.
func signInAddress(site string, p pending) string {
	params := [][2]string{
		{"openid.ns", "http://specs.openid.net/auth/2.0"},
		{"openid.claimed_id", "http://specs.openid.net/auth/2.0/identifier_select"},
		{"openid.identity", "http://specs.openid.net/auth/2.0/identifier_select"},
		{"openid.mode", "checkid_setup"},
		{"openid.oa2.scope", "device_auth_access"},
		{"openid.ns.oa2", "http://www.amazon.com/ap/ext/oauth/2"},
		{"openid.oa2.response_type", "code"},
		{"openid.oa2.code_challenge_method", "S256"},
		{"openid.oa2.client_id", "device:" + p.ClientID},
		{"openid.return_to", "https://" + site},
		{"openid.assoc_handle", "amzn_sonic_games_launcher"},
		{"pageId", "amzn_sonic_games_launcher"},
		{"openid.oa2.code_challenge", challenge(p.Verifier)},
	}
	parts := make([]string, len(params))
	for i, kv := range params {
		parts[i] = kv[0] + "=" + url.QueryEscape(kv[1])
	}
	return "https://" + site + "/ap/signin?" + strings.Join(parts, "&")
}

// landing is what can be told about a landing address without telling the code.
type landing struct {
	Host   string   `json:"host"`
	Path   string   `json:"path"`
	Params []string `json:"params"`
}

// extractCode reads the authorization code out of what the player pasted: the landing
// address, or the bare code.
func extractCode(pasted string) (string, *landing, error) {
	pasted = strings.TrimSpace(pasted)
	if pasted == "" {
		return "", nil, errors.New("nothing was pasted")
	}
	if strings.ContainsAny(pasted, " \t\r\n") {
		return "", nil, errors.New("what was pasted has spaces in it: neither an address nor a code")
	}
	if !strings.Contains(pasted, "://") {
		return pasted, nil, nil
	}
	u, err := url.Parse(pasted)
	if err != nil {
		return "", nil, errors.New("what was pasted is not an address")
	}
	q := u.Query()
	l := &landing{Host: u.Host, Path: u.Path}
	for k := range q {
		l.Params = append(l.Params, k)
	}
	sort.Strings(l.Params)
	code := q.Get("openid.oa2.authorization_code")
	if code == "" {
		return "", l, fmt.Errorf("the address has no openid.oa2.authorization_code; it has %v", l.Params)
	}
	return code, l, nil
}

const alnum = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"

// madeUp returns a value shaped like real that Amazon never issued: the same length and
// beginning, with the end replaced by random characters.
func madeUp(real string) string {
	n := 12
	if len(real) < 2*n {
		n = len(real)
	}
	if n == 0 {
		n = 32
	}
	for {
		tail := randomBytes(n)
		for i := range tail {
			tail[i] = alnum[int(tail[i])%len(alnum)]
		}
		out := real[:max(len(real)-n, 0)] + string(tail)
		if out != real {
			return out
		}
	}
}

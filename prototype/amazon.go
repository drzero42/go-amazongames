package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// A request to Amazon, and under which label its answer is kept.
type request struct {
	label  string
	url    string
	header map[string]string
	body   any
}

type answer struct {
	status int
	header http.Header
	body   []byte
	file   string
}

var httpClient = &http.Client{
	Timeout: 30 * time.Second,
	// What Amazon answers is what is recorded, a redirect included.
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// send posts r to Amazon and keeps the request and the raw answer under .local/raw.
func send(r request) (*answer, error) {
	body, err := json.Marshal(r.body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequest(http.MethodPost, r.url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range r.header {
		req.Header.Set(k, v)
	}
	started := time.Now()
	resp, err := httpClient.Do(req) //nolint:gosec // the address is Amazon's, or one given on the command line
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	a := &answer{status: resp.StatusCode, header: resp.Header, body: raw}

	record := map[string]any{
		"time":    started.Format(time.RFC3339),
		"took_ms": time.Since(started).Milliseconds(),
		"request": map[string]any{"method": "POST", "url": r.url, "header": req.Header, "body": json.RawMessage(body),
			"also_sent": "Go's own Accept-Encoding: gzip, and User-Agent: Go-http-client where no User-Agent is listed"},
		"answer": map[string]any{"status": resp.StatusCode, "header": resp.Header, "body": string(raw)},
	}
	dir := filepath.Join(localDir, "raw")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	a.file = filepath.Join(dir, started.Format("20060102-150405.000")+"-"+r.label+".json")
	data, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return nil, err
	}
	// An answer that could not be kept is still an answer: a registration must not be lost to it.
	if err := os.WriteFile(a.file, data, 0o600); err != nil {
		fmt.Fprintln(os.Stderr, "prototype: the raw answer was not kept:", err)
		a.file = "nowhere"
	}
	return a, nil
}

// report prints what Amazon answered, with nothing secret in it.
func report(a *answer, secrets []secret) {
	fmt.Printf("status: %d\n", a.status)
	names := make([]string, 0, len(a.header))
	for k := range a.header {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, k := range names {
		v := redactText(strings.Join(a.header[k], ", "), secrets)
		if strings.Contains(strings.ToLower(k), "cookie") || len(v) > longText {
			v = fmt.Sprintf("<text, %d characters>", len(v))
		}
		fmt.Printf("  %s: %s\n", k, v)
	}
	var doc any
	if err := json.Unmarshal(a.body, &doc); err != nil {
		text := redactText(string(a.body), secrets)
		fmt.Printf("body: not JSON, %d bytes", len(a.body))
		if len(text) > 300 {
			text = strings.ToValidUTF8(text[:300], "") + "…"
		}
		fmt.Printf(": %q\n", text)
	} else {
		out, err := json.MarshalIndent(redact(doc, "", false, secrets), "", "  ")
		if err != nil {
			panic(err)
		}
		shown := strings.NewReplacer(`\u003c`, "<", `\u003e`, ">").Replace(string(out))
		fmt.Printf("body:\n%s\n", shown)
	}
	fmt.Printf("kept in: %s\n", a.file)
}

// dig follows keys into decoded JSON and returns what is there, or nil.
func dig(v any, keys ...string) any {
	for _, k := range keys {
		m, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = m[k]
	}
	return v
}

func digText(v any, keys ...string) string {
	s, _ := dig(v, keys...).(string)
	return s
}

// seconds reads expires_in, which Amazon may give as text or as a number.
func seconds(v any) (time.Duration, string) {
	switch t := v.(type) {
	case string:
		n, err := strconv.ParseFloat(t, 64)
		if err != nil {
			return 0, fmt.Sprintf("text that is not a number: %q", t)
		}
		return time.Duration(n * float64(time.Second)), "text"
	case float64:
		return time.Duration(t * float64(time.Second)), "a number"
	default:
		return 0, fmt.Sprintf("missing or %T", v)
	}
}

func registerRequest(label string, id identity, api string, p pending, code string, deviceName *string) request {
	return request{
		label: label,
		url:   "https://" + api + "/auth/register",
		body: map[string]any{
			"auth_data": map[string]any{
				"authorization_code":        code,
				"client_domain":             "DeviceLegacy",
				"client_id":                 p.ClientID,
				"code_algorithm":            "SHA-256",
				"code_verifier":             p.Verifier,
				"use_global_authentication": false,
			},
			"registration_data": map[string]any{
				"app_name":      id.AppName,
				"app_version":   id.AppVersion,
				"device_model":  id.DeviceModel,
				"device_name":   deviceName,
				"device_serial": p.Serial,
				"device_type":   id.DeviceType,
				"domain":        "Device",
				"os_version":    id.OSVersion,
			},
			"requested_extensions": []string{"customer_info", "device_info"},
			"requested_token_type": []string{"bearer", "mac_dms"},
			"user_context_map":     map[string]any{},
		},
	}
}

func renewRequest(id identity, api, refreshToken string) request {
	return request{
		label: "renew",
		url:   "https://" + api + "/auth/token",
		body: map[string]any{
			"source_token":         refreshToken,
			"source_token_type":    "refresh_token",
			"requested_token_type": "access_token",
			"app_name":             id.AppName,
			"app_version":          id.AppVersion,
		},
	}
}

func signOutRequest(api, accessToken string) request {
	return request{
		label:  "signout",
		url:    "https://" + api + "/auth/deregister",
		header: map[string]string{"Authorization": "bearer " + accessToken},
		body:   map[string]any{"requested_extensions": []string{"customer_info", "device_info"}},
	}
}

func libraryRequest(id identity, accessToken, hash string) request {
	return request{
		label: "library",
		url:   "https://gaming.amazon.com/api/distribution/entitlements",
		header: map[string]string{
			"X-Amz-Target":     "com.amazon.animusdistributionservice.entitlement.AnimusEntitlementsService.GetEntitlements",
			"x-amzn-token":     accessToken,
			"User-Agent":       id.LibraryUserAgent,
			"Content-Encoding": "amz-1.0",
		},
		body: map[string]any{
			"Operation":       "GetEntitlements",
			"clientId":        "Sonic",
			"syncPoint":       nil,
			"nextToken":       nil,
			"maxResults":      50,
			"productIdFilter": nil,
			"keyId":           id.KeyID,
			"hardwareHash":    hash,
		},
	}
}

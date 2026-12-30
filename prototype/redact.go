package main

import (
	"fmt"
	"regexp"
	"strings"
)

// A secret is a value that must not be printed, and what is printed in its place.
type secret struct{ value, label string }

// Keys whose text values are never printed, whatever they hold.
var secretKey = regexp.MustCompile(`(?i)token$|_token|private_key|serial|user_id|customer_id|^name$|given_name|authorization_code|code_verifier|email|cookie`)

// Text longer than this is not printed: it is more likely a credential than a message.
const longText = 160

// redactText replaces every known secret in s by its label.
func redactText(s string, secrets []secret) string {
	for _, sec := range secrets {
		if len(sec.value) >= 2 {
			s = strings.ReplaceAll(s, sec.value, "<"+sec.label+">")
		}
	}
	return s
}

// redact returns v, decoded JSON, with the text that could be a secret replaced by a
// description of it. hide forces that for every text below v.
func redact(v any, key string, hide bool, secrets []secret) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, child := range t {
			out[k] = redact(child, k, hide || k == "customer_info" || secretKey.MatchString(k), secrets)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, child := range t {
			out[i] = redact(child, key, hide, secrets)
		}
		return out
	case string:
		// Hidden text is hidden whole: replacing a known secret inside it would print the rest.
		if hide || secretKey.MatchString(key) || len(t) > longText {
			return fmt.Sprintf("<text, %d characters>", len(t))
		}
		return redactText(t, secrets)
	default:
		return v
	}
}

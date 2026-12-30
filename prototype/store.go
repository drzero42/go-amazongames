package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

// Everything the prototype keeps is under here, which git ignores.
const localDir = ".local"

// pending is the pending sign-in: what is needed between starting to sign in and finishing. The code
// is kept too, so that it can be sent a second time.
type pending struct {
	Site     string `json:"site"`
	Serial   string `json:"serial"`
	ClientID string `json:"client_id"`
	Verifier string `json:"verifier"`
	Code     string `json:"code,omitempty"`
}

type signIn struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	ExpiresAt    time.Time `json:"expires_at"`
	UserID       string    `json:"user_id"`
	Name         string    `json:"name"`
	GivenName    string    `json:"given_name"`
}

type state struct {
	Pending pending  `json:"pending"`
	Landing *landing `json:"landing,omitempty"`
	SignIn  *signIn  `json:"sign_in,omitempty"`
}

func checkRepoRoot() error {
	if _, err := os.Stat("go.mod"); err != nil {
		return errors.New("run this from the repository root: go run ./prototype <step>")
	}
	return nil
}

var plainName = regexp.MustCompile(`^[a-z0-9-]+$`)

func statePath(name string) string { return filepath.Join(localDir, name+".json") }

func loadState(name string) (*state, error) {
	if !plainName.MatchString(name) {
		return nil, fmt.Errorf("-name %q: use lower-case letters, digits and hyphens", name)
	}
	data, err := os.ReadFile(statePath(name)) //nolint:gosec // the name comes from the command line of a throwaway program
	if err != nil {
		return nil, fmt.Errorf("nothing named %q under %s: %w", name, localDir, err)
	}
	var s state
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

func saveState(name string, s *state) error {
	if !plainName.MatchString(name) {
		return fmt.Errorf("-name %q: use lower-case letters, digits and hyphens", name)
	}
	if err := os.MkdirAll(localDir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(statePath(name), data, 0o600) //nolint:gosec // as in loadState
}

// secrets lists every value of s that must not be printed.
func (s *state) secrets() []secret {
	out := []secret{
		{s.Pending.Serial, "serial"},
		{s.Pending.ClientID, "client id"},
		{s.Pending.Verifier, "verifier"},
		{s.Pending.Code, "code"},
		{hardwareHash(s.Pending.Serial), "hardware hash"},
	}
	if s.SignIn != nil {
		out = append(out,
			secret{s.SignIn.AccessToken, "access token"},
			secret{s.SignIn.RefreshToken, "refresh token"},
			secret{s.SignIn.UserID, "account id"},
			secret{s.SignIn.Name, "name"},
			secret{s.SignIn.GivenName, "given name"},
		)
	}
	return out
}

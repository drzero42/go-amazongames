// Command prototype checks docs/amazon-games-services.md against Amazon, step by step.
// It is thrown away once the description is validated: see issue #7.
//
// Run it from the repository root: go run ./prototype <step> [flags].
package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

const usage = `steps:
  signin    start signing in, wait for the landing address, register the device (the player runs this)
  code      send a registration with the code used before (-again) or a made-up one (-made-up)
  renew     renew the access token
  library   ask for the library
  signout   deregister the device
  show      print what is kept under a name, without its secrets
  shape     print a kept answer again, without its secrets: shape [-name N] <file under .local/raw>

every step takes -name, under which the pending sign-in and the sign-in are kept in .local (default "first")`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "prototype:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	if err := checkRepoRoot(); err != nil {
		return err
	}
	fs := flag.NewFlagSet(args[0], flag.ContinueOnError)
	id := defaultIdentity()
	name := fs.String("name", "first", "the name the pending sign-in and the sign-in are kept under in .local")
	api := fs.String("api", "api.amazon.com", "the host of the sign-in service")
	site := fs.String("site", "www.amazon.com", "the Amazon site the player signs in on")
	deviceName := fs.String("device-name", "", "a device name to send with the registration")
	again := fs.Bool("again", false, "send the code that was used before")
	fake := fs.Bool("made-up", false, "send a code or token Amazon never issued")
	hash := fs.String("hardware-hash", "", "a hardwareHash to send in place of the serial's")
	fs.StringVar(&id.AppVersion, "app-version", id.AppVersion, "the app version")
	fs.StringVar(&id.LibraryUserAgent, "user-agent", id.LibraryUserAgent, "the user-agent of the library call")
	fs.StringVar(&id.KeyID, "key-id", id.KeyID, "the keyId of the library call")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	// Nothing given means null in the registration, as the description has it.
	var sentDeviceName *string
	if *deviceName != "" {
		sentDeviceName = deviceName
	}

	switch args[0] {
	case "signin":
		return stepSignIn(id, *name, *site, *api, sentDeviceName)
	case "code":
		return stepCode(id, *name, *api, *again, *fake)
	case "renew":
		return stepRenew(id, *name, *api, *fake)
	case "library":
		return stepLibrary(id, *name, *hash, *fake)
	case "signout":
		return stepSignOut(*name, *api, *fake)
	case "show":
		return stepShow(*name)
	case "shape":
		return stepShape(*name, fs.Arg(0))
	default:
		return errors.New(usage)
	}
}

func stepSignIn(id identity, name, site, api string, deviceName *string) error {
	if kept, err := loadState(name); err == nil && kept.Pending.Code != "" {
		return fmt.Errorf("a code or a sign-in is already kept under %q; choose another -name", name)
	}
	serial := newSerial()
	s := &state{Pending: pending{Site: site, Serial: serial, ClientID: clientID(serial), Verifier: newVerifier()}}
	if err := saveState(name, s); err != nil {
		return err
	}
	fmt.Printf("Open this address in a browser and sign in:\n\n%s\n\n", signInAddress(site, s.Pending))
	fmt.Print("Then paste the address the browser landed on (or the bare code) and press Enter:\n> ")
	pasted, err := bufio.NewReaderSize(os.Stdin, 1<<16).ReadString('\n')
	if err != nil && pasted == "" {
		return err
	}
	code, l, err := extractCode(pasted)
	s.Landing = l
	if err != nil {
		if saveErr := saveState(name, s); saveErr != nil {
			return saveErr
		}
		return err
	}
	s.Pending.Code = code
	if err := saveState(name, s); err != nil {
		return err
	}
	return register("register", id, name, api, s, code, deviceName)
}

// register sends the registration and, when Amazon accepts it, keeps the sign-in.
func register(label string, id identity, name, api string, s *state, code string, deviceName *string) error {
	sent := time.Now()
	a, err := send(registerRequest(label, id, api, s.Pending, code, deviceName))
	if err != nil {
		return err
	}
	var doc any
	if json.Unmarshal(a.body, &doc) == nil {
		if success := dig(doc, "response", "success"); success != nil && s.SignIn == nil {
			life, kind := seconds(dig(success, "tokens", "bearer", "expires_in"))
			s.SignIn = &signIn{
				AccessToken:  digText(success, "tokens", "bearer", "access_token"),
				RefreshToken: digText(success, "tokens", "bearer", "refresh_token"),
				ExpiresAt:    sent.Add(life),
				UserID:       digText(success, "extensions", "customer_info", "user_id"),
				Name:         digText(success, "extensions", "customer_info", "name"),
				GivenName:    digText(success, "extensions", "customer_info", "given_name"),
			}
			if err := saveState(name, s); err != nil {
				return err
			}
			fmt.Printf("signed in; expires_in is %s, %s\n", kind, life)
			fmt.Printf("device serial as sent: %t\n",
				digText(success, "extensions", "device_info", "device_serial_number") == s.Pending.Serial)
		}
	}
	report(a, append(s.secrets(), secret{code, "code as sent"}))
	return nil
}

func stepCode(id identity, name, api string, again, fake bool) error {
	s, err := loadState(name)
	if err != nil {
		return err
	}
	if again == fake {
		return errors.New("give one of -again and -made-up")
	}
	if s.Pending.Code == "" {
		return errors.New("no code is kept under this name")
	}
	// With no sign-in kept yet, -again is how a registration that never got an answer is retried.
	code, label := s.Pending.Code, "code-again"
	if fake {
		code, label = madeUp(code), "code-made-up"
	}
	return register(label, id, name, api, s, code, nil)
}

func stepRenew(id identity, name, api string, fake bool) error {
	s, err := needSignIn(name)
	if err != nil {
		return err
	}
	token := s.SignIn.RefreshToken
	if fake {
		token = madeUp(token)
	}
	sent := time.Now()
	a, err := send(renewRequest(id, api, token))
	if err != nil {
		return err
	}
	var doc any
	if !fake && a.status == 200 && json.Unmarshal(a.body, &doc) == nil {
		if access := digText(doc, "access_token"); access != "" {
			life, kind := seconds(dig(doc, "expires_in"))
			fmt.Printf("renewed; expires_in is %s, %s\n", kind, life)
			fmt.Printf("access token changed: %t\n", access != s.SignIn.AccessToken)
			switch refresh := digText(doc, "refresh_token"); refresh {
			case "":
				fmt.Println("refresh token in the answer: none")
			case s.SignIn.RefreshToken:
				fmt.Println("refresh token in the answer: the same")
			default:
				fmt.Println("refresh token in the answer: a new one")
				s.SignIn.RefreshToken = refresh
			}
			old := secret{s.SignIn.AccessToken, "earlier access token"}
			s.SignIn.AccessToken, s.SignIn.ExpiresAt = access, sent.Add(life)
			if err := saveState(name, s); err != nil {
				return err
			}
			report(a, append(s.secrets(), old))
			return nil
		}
	}
	report(a, append(s.secrets(), secret{token, "refresh token as sent"}))
	return nil
}

func stepLibrary(id identity, name, hash string, fake bool) error {
	s, err := needSignIn(name)
	if err != nil {
		return err
	}
	token := s.SignIn.AccessToken
	if fake {
		token = madeUp(token)
	}
	if hash == "" {
		hash = hardwareHash(s.Pending.Serial)
	}
	a, err := send(libraryRequest(id, token, hash))
	if err != nil {
		return err
	}
	var doc any
	if json.Unmarshal(a.body, &doc) == nil {
		switch list := dig(doc, "entitlements").(type) {
		case []any:
			fmt.Printf("entitlements: a list of %d\n", len(list))
		case nil:
			fmt.Println("entitlements: missing or null")
		default:
			fmt.Printf("entitlements: %T\n", list)
		}
	}
	report(a, append(s.secrets(), secret{token, "access token as sent"}))
	return nil
}

func stepSignOut(name, api string, fake bool) error {
	s, err := needSignIn(name)
	if err != nil {
		return err
	}
	token := s.SignIn.AccessToken
	if fake {
		token = madeUp(token)
	}
	a, err := send(signOutRequest(api, token))
	if err != nil {
		return err
	}
	report(a, append(s.secrets(), secret{token, "access token as sent"}))
	return nil
}

func stepShow(name string) error {
	s, err := loadState(name)
	if err != nil {
		return err
	}
	fmt.Printf("site: %s\ncode kept: %t\n", s.Pending.Site, s.Pending.Code != "")
	if s.Landing != nil {
		fmt.Printf("landed on: host %s, path %q, parameters %v\n", s.Landing.Host, s.Landing.Path, s.Landing.Params)
	}
	if s.SignIn == nil {
		fmt.Println("not signed in")
		return nil
	}
	fmt.Printf("signed in; access token runs out %s (in %s)\n",
		s.SignIn.ExpiresAt.Format("2006-01-02 15:04:05 MST"), time.Until(s.SignIn.ExpiresAt).Round(time.Second))
	fmt.Printf("lengths: access token %d, refresh token %d, account id %d\n",
		len(s.SignIn.AccessToken), len(s.SignIn.RefreshToken), len(s.SignIn.UserID))
	return nil
}

func needSignIn(name string) (*state, error) {
	s, err := loadState(name)
	if err != nil {
		return nil, err
	}
	if s.SignIn == nil {
		return nil, fmt.Errorf("signing in was never finished under %q", name)
	}
	return s, nil
}

// stepShape prints an answer kept earlier, hidden as it was when it came.
func stepShape(name, file string) error {
	s, err := loadState(name)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(filepath.Join(localDir, "raw", filepath.Base(file))) //nolint:gosec // only a file under .local/raw
	if err != nil {
		return err
	}
	var record struct {
		Request struct {
			Header http.Header     `json:"header"`
			Body   json.RawMessage `json:"body"`
		} `json:"request"`
		Answer struct {
			Status int         `json:"status"`
			Header http.Header `json:"header"`
			Body   string      `json:"body"`
		} `json:"answer"`
	}
	if err := json.Unmarshal(data, &record); err != nil {
		return err
	}
	report(&answer{status: record.Answer.Status, header: record.Answer.Header, body: []byte(record.Answer.Body), file: file}, s.secrets())
	return nil
}

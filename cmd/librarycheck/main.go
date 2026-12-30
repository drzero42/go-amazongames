// Command librarycheck signs in to an Amazon Games account, reads its library
// once, signs out again and prints a report on what Amazon answered. It is
// for an account that owns games, which is what shows how Amazon's library
// service behaves: what an entitlement holds, how a library of more than one
// page is read, and what a syncPoint does.
//
//	go run github.com/drzero42/go-amazongames/cmd/librarycheck@latest
//
// The run asks for one sign-in in a browser. It talks to Amazon only, keeps
// the sign-in in memory only and writes nothing to disk. The device it
// registers on the account is named "go-amazongames probe" and is removed
// again before the run ends, also when the library could not be read or the
// run is interrupted.
//
// The report is meant to be posted in public as it is. It holds counts, field
// names, the HTTP statuses of Amazon's answers and, for a field that has only
// a few different values, those values. It holds no title, no product or
// entitlement id, no token, no date and nothing that names the account: see
// report.go for the rules a value must pass to be printed.
//
// The files: main.go is the run, amazon.go is everything sent to Amazon that
// the client does not send itself, and report.go is what gets printed.
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	amazongames "github.com/drzero42/go-amazongames"
)

// deviceName is what the device this run registers is called on the
// player's Amazon account.
const deviceName = "go-amazongames probe"

// The report is printed between these two lines, so that the player can
// post it without what was typed and pasted above it.
const (
	reportStarts = "----- the report starts below this line: post only what is between the two lines -----"
	reportEnds   = "----- the report ends above this line -----"
)

// settings are what a run is made with. main gives it Amazon and the
// terminal; the tests give it a fake Amazon.
type settings struct {
	transport http.RoundTripper
	// endpoints replace Amazon's addresses. Empty ones stay Amazon's.
	endpoints amazongames.Endpoints
	options   []amazongames.Option
	in        io.Reader
	out       io.Writer
	now       func() time.Time
	// pause is the time between two of this program's own requests, and
	// settle how long Amazon is given to notice a claim.
	pause  time.Duration
	settle time.Duration
}

func main() {
	os.Exit(realMain())
}

func realMain() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ok := run(ctx, settings{
		transport: http.DefaultTransport,
		in:        os.Stdin,
		out:       os.Stdout,
		now:       time.Now,
		pause:     time.Second,
		settle:    10 * time.Second,
	})
	if !ok {
		return 1
	}
	return 0
}

// run is one whole run. It reports whether the library was read and the
// device signed out.
func run(ctx context.Context, cfg settings) bool {
	out := cfg.out
	rec := &recorder{next: cfg.transport}
	opts := append([]amazongames.Option{
		amazongames.WithDeviceName(deviceName),
		amazongames.WithEndpoints(cfg.endpoints),
	}, cfg.options...)
	client, err := amazongames.New(&http.Client{Transport: rec, Timeout: 30 * time.Second}, opts...)
	if err != nil {
		fmt.Fprintln(out, "Could not start:", err)
		return false
	}
	lines := readLines(cfg.in)

	pending, address := client.StartSignIn()
	fmt.Fprintln(out, "1. Open this address in a browser and sign in to Amazon:")
	fmt.Fprintln(out)
	fmt.Fprintln(out, address)
	fmt.Fprintln(out)
	fmt.Fprintln(out, "2. The browser ends on Amazon's front page. Paste the whole address of that page")
	fmt.Fprintln(out, "   here and press Enter. If the terminal cuts a long address short, paste only the")
	fmt.Fprintln(out, "   value of openid.oa2.authorization_code from it.")
	pasted, ok := nextLine(ctx, lines)
	if !ok {
		fmt.Fprintln(out, "Stopped before signing in. Nothing was registered at Amazon.")
		return false
	}
	code, err := amazongames.AuthorizationCode(pasted)
	if err != nil {
		fmt.Fprintln(out, "There is no authorization code in that. Nothing was registered at Amazon.")
		return false
	}

	started := cfg.now()
	signIn, err := client.SignIn(ctx, pending, code)
	if err != nil {
		fmt.Fprintln(out, "Signing in failed:", errorKind(err))
		if !errors.Is(err, amazongames.ErrCodeRefused) {
			fmt.Fprintf(out, "If Amazon registered a device all the same, it is named %q and this program cannot remove it.\n", deviceName)
		}
		return false
	}
	rep := &report{secrets: secretsOf(signIn)}

	fmt.Fprintln(out, "Signed in. Reading the library...")
	library, libraryErr := client.Library(ctx, signIn)
	rep.library(library, libraryErr, rec.answers())

	if libraryErr == nil {
		p := &probe{
			http:     &http.Client{Transport: cfg.transport, Timeout: 30 * time.Second},
			endpoint: cfg.endpoints.Library,
			pause:    cfg.pause,
			maxPages: len(rec.answers()) + 2,
		}
		signIn = askSince(ctx, cfg, client, p, signIn, started, library, lines, rep)
		// This is asked last: should Amazon end a sign-in over it, nothing
		// else is lost.
		if a, err := p.wrongHash(ctx, signIn); err == nil {
			rep.wrongHash(a, len(rec.answers()[0].entitlements))
		}
	}

	signedOut := signOut(client, signIn, out)

	fmt.Fprintln(out)
	fmt.Fprintln(out, reportStarts)
	rep.print(out)
	fmt.Fprintln(out, reportEnds)
	return libraryErr == nil && signedOut
}

// askSince asks the library service what changed since a number of dates,
// which is what a syncPoint is for, and offers the player to claim a game in
// between so that something has changed. It returns the sign-in, renewed if
// the wait made that necessary.
func askSince(ctx context.Context, cfg settings, client *amazongames.Client, p *probe, signIn amazongames.SignIn,
	started time.Time, library []amazongames.Entitlement, lines <-chan string, rep *report) amazongames.SignIn {
	out := cfg.out
	owned := map[string]bool{}
	for _, e := range library {
		owned[e.Product.ID] = true
	}
	monthAgo, yearAgo := started.AddDate(0, 0, -30), started.AddDate(-1, 0, 0)
	// The unit of a syncPoint is not known. A date sent in the wrong unit is
	// either in 1970 or tens of thousands of years ahead, so the two answers
	// to one date tell the unit. A year ago is asked for as well, since a
	// library gathered over years has something on either side of it.
	questions := []question{
		{"0", 0},
		{"a year before the run, as seconds", yearAgo.Unix()},
		{"a year before the run, as milliseconds", yearAgo.UnixMilli()},
		{"30 days before the run, as seconds", monthAgo.Unix()},
		{"30 days before the run, as milliseconds", monthAgo.UnixMilli()},
		{"the start of the run, as seconds", started.Unix()},
		{"the start of the run, as milliseconds", started.UnixMilli()},
	}
	fmt.Fprintln(out, "Asking what changed since a few dates...")
	for _, q := range questions {
		rep.since(p.since(ctx, signIn, q), owned)
	}
	if ctx.Err() != nil {
		return signIn
	}

	fmt.Fprintln(out)
	fmt.Fprintln(out, "3. Optional. If you have a free game waiting at https://gaming.amazon.com, claim it")
	fmt.Fprintln(out, "   now, then type \"claimed\" here and press Enter. A claimed game stays on your")
	fmt.Fprintln(out, "   account. To skip this, just press Enter.")
	answer, _ := nextLine(ctx, lines)
	if !strings.EqualFold(answer, "claimed") {
		rep.line("THE CLAIM: skipped")
		rep.line("")
		return signIn
	}
	rep.line("THE CLAIM: the player says a game was claimed")
	rep.line("")
	if err := sleep(ctx, cfg.settle); err != nil {
		return signIn
	}
	if fresh, _, err := client.Fresh(ctx, signIn); err == nil {
		signIn = fresh
	}
	for _, q := range questions[len(questions)-2:] {
		q.label += ", asked after the claim"
		rep.since(p.since(ctx, signIn, q), owned)
	}
	return signIn
}

// signOut removes the device from the player's Amazon account. It runs on
// every path that signed in, and with a context of its own, so that an
// interrupted run still signs out.
func signOut(client *amazongames.Client, signIn amazongames.SignIn, out io.Writer) bool {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	// Signing out needs an access token that still works.
	if fresh, _, err := client.Fresh(ctx, signIn); err == nil {
		signIn = fresh
	}
	if err := client.SignOut(ctx, signIn); err != nil {
		fmt.Fprintln(out)
		fmt.Fprintln(out, "SIGNING OUT FAILED:", errorKind(err))
		fmt.Fprintf(out, "A device named %q may still be registered on your Amazon account.\n", deviceName)
		fmt.Fprintln(out, "This program cannot remove it in a later run. Please say so when you post the report.")
		return false
	}
	fmt.Fprintf(out, "Signed out: Amazon has removed the device %q.\n", deviceName)
	return true
}

// readLines reads the input line by line for as long as the program runs.
func readLines(in io.Reader) <-chan string {
	lines := make(chan string)
	go func() {
		defer close(lines)
		r := bufio.NewReaderSize(in, 1<<16)
		for {
			line, err := r.ReadString('\n')
			if line != "" || err == nil {
				lines <- strings.TrimSpace(line)
			}
			if err != nil {
				return
			}
		}
	}()
	return lines
}

// nextLine waits for the next line of input. It reports false when the run
// was interrupted or the input has ended.
func nextLine(ctx context.Context, lines <-chan string) (string, bool) {
	select {
	case <-ctx.Done():
		return "", false
	case line, ok := <-lines:
		return line, ok
	}
}

// sleep waits for d or until ctx is done.
func sleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

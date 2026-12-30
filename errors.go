package amazongames

import (
	"fmt"
	"net/http"
	"strings"
	"time"
)

// Sentinel is the type of this package's Err constants. Being constants,
// they cannot be reassigned. Test for one with [errors.Is].
type Sentinel string

// Error returns the sentinel's text.
func (s Sentinel) Error() string { return string(s) }

// What can go wrong, as a caller needs to tell it apart.
const (
	// ErrNoCode: what the player pasted holds no authorization code.
	ErrNoCode Sentinel = "amazongames: there is no authorization code in what was pasted"
	// ErrCodeRefused: Amazon refused the authorization code. It was mistyped
	// or has been used before, and Amazon answers the same for both. The
	// player starts signing in again.
	ErrCodeRefused Sentinel = "amazongames: Amazon refused the authorization code"
	// ErrSignInAgain: the refresh token no longer works, so the stored
	// sign-in is dead and the player must sign in again. It is also what
	// renewing fails with when the sign-in has no refresh token: that is not
	// sent to Amazon.
	ErrSignInAgain Sentinel = "amazongames: the sign-in no longer works, the player must sign in again"
	// ErrUnauthorized: the access token is not accepted, and renewing the
	// sign-in is the thing to try. The library service said so with a 401 or
	// a 403, or the call was not sent to Amazon because the sign-in has no
	// access token or its access token has run out. Signing
	// out fails with it when Amazon refuses the access token: the device is
	// then still registered.
	ErrUnauthorized Sentinel = "amazongames: Amazon did not accept the access token"
	// ErrRateLimited: Amazon answered 429, and waiting as long as the client
	// was allowed to did not help.
	ErrRateLimited Sentinel = "amazongames: rate limited by Amazon"
	// ErrUnreachable: the request got no answer from Amazon.
	ErrUnreachable Sentinel = "amazongames: Amazon could not be reached"
	// ErrUnexpectedAnswer: Amazon answered with something the client does
	// not understand: a status or a refusal it gives no meaning, a page that
	// is not JSON, or JSON of another shape than expected. It usually means
	// Amazon has changed.
	ErrUnexpectedAnswer Sentinel = "amazongames: Amazon answered with something unexpected"
)

// Error is a failure Amazon answered with. It says which service answered
// what, so "Amazon changed" can be told from "the player must sign in
// again".
type Error struct {
	// Service is the service that was asked and Call what it was asked for,
	// in words. Neither holds a secret.
	Service Service
	Call    string
	// Status is the HTTP status of the answer.
	Status int

	// Code and Message are what Amazon's error document says, when the
	// answer was one: the sign-in service's response.error.code and
	// response.error.message, or its error and error_description, or the
	// library service's __type.
	Code    string
	Message string

	// ContentType and Body describe an answer that was not a success: Body
	// is the start of what Amazon sent with a status of 400 or more. It is
	// empty for any other answer, which may hold tokens.
	ContentType string
	Body        string

	// Err is why the answer could not be read, when that is what failed.
	Err error

	// kind is what the call that was made takes Status and Code to mean, or
	// empty when it gives them no meaning. Only the call can tell: Amazon
	// refuses a code and a refresh token with the same Code.
	kind Sentinel
}

func (e *Error) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "amazongames: %s: the %s service answered %d", e.Call, e.Service, e.Status)
	switch {
	case e.Code != "":
		fmt.Fprintf(&b, " %s", e.Code)
		if e.Message != "" {
			fmt.Fprintf(&b, ": %s", e.Message)
		}
	case e.Err != nil:
		fmt.Fprintf(&b, ", which could not be read: %v", e.Err)
	case e.Body != "":
		fmt.Fprintf(&b, " with %q", e.Body)
	}
	return b.String()
}

// Unwrap returns why the answer could not be read, if that is what failed.
func (e *Error) Unwrap() error { return e.Err }

// Is reports whether the error is of the kind target names, so that
// errors.Is(err, ErrSignInAgain) and the like work.
func (e *Error) Is(target error) bool {
	s, ok := target.(Sentinel)
	if !ok {
		return false
	}
	if e.kind != "" {
		return s == e.kind
	}
	// A bare 429 is a rate limit, which is nothing unexpected.
	return s == ErrUnexpectedAnswer && e.Status != http.StatusTooManyRequests
}

// UnreachableError is a request that got no answer: the name did not
// resolve, the connection failed, or it timed out. A context that was
// cancelled or ran out is not one: that error is returned as it is.
type UnreachableError struct {
	Service Service
	Call    string
	Err     error
}

func (e *UnreachableError) Error() string {
	return fmt.Sprintf("amazongames: %s: the %s service could not be reached: %v", e.Call, e.Service, e.Err)
}

// Unwrap returns the transport's error.
func (e *UnreachableError) Unwrap() error { return e.Err }

// Is reports whether target is [ErrUnreachable].
func (e *UnreachableError) Is(target error) bool { return target == ErrUnreachable }

// RateLimitError is a rate limit the client could not wait out, within the
// patience it was given or before the context ended.
type RateLimitError struct {
	Service Service
	Call    string
	// Waited is how long the client waited before giving up.
	Waited time.Duration
	// RetryAfter is how long Amazon said to wait, when it said: zero
	// otherwise.
	RetryAfter time.Duration
	// Answer is the answer that carried the limit. The client always sets
	// it; it is nil only when a caller constructs a RateLimitError without
	// one.
	Answer *Error
	// Cause is the context's error, when the context ended the waiting.
	Cause error
}

func (e *RateLimitError) Error() string {
	s := fmt.Sprintf("amazongames: %s: rate limited by the %s service", e.Call, e.Service)
	if e.Answer != nil {
		s += fmt.Sprintf(" (status %d)", e.Answer.Status)
	}
	s += fmt.Sprintf(", gave up after waiting %s", e.Waited.Round(time.Second))
	if e.RetryAfter > 0 {
		s += fmt.Sprintf("; Amazon said to wait %s", e.RetryAfter.Round(time.Second))
	}
	return s
}

// Unwrap returns the answer that carried the limit, unless a caller
// constructed the error without one, and the context's error when the
// context ended the waiting.
func (e *RateLimitError) Unwrap() []error {
	var errs []error
	if e.Answer != nil {
		errs = append(errs, e.Answer)
	}
	if e.Cause != nil {
		errs = append(errs, e.Cause)
	}
	return errs
}

// Is reports whether target is [ErrRateLimited].
func (e *RateLimitError) Is(target error) bool { return target == ErrRateLimited }

// notSentError is a call the client did not send to Amazon, because what it
// was given cannot work. It is of the kind Amazon's own refusal would have
// been, or of none.
type notSentError struct {
	call, why string
	kind      Sentinel
}

func (e *notSentError) Error() string {
	return "amazongames: " + e.call + ": not sent to Amazon: " + e.why
}

// Is reports whether target is the kind of refusal the call would have met.
func (e *notSentError) Is(target error) bool { return e.kind != "" && target == e.kind }

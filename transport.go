package amazongames

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// request is one request to Amazon, made for a call. Every request the
// client makes is a POST of a JSON document.
type request struct {
	service Service
	// call says what the caller asked for, in words, for error messages.
	call string
	url  string
	// header is what the request is sent with besides its Content-Type.
	header http.Header
	// body is marshalled to the JSON document that is sent.
	body any
	// refusals are the codes of the 400s the call gives a meaning, and the
	// kind of error each one is.
	refusals map[string]Sentinel
	// statuses are the statuses the call gives a meaning, whatever the
	// answer holds.
	statuses map[int]Sentinel
}

// The waits between tries when Amazon limits the requests and does not say
// how long to wait. Nobody has seen Amazon limit a request, so these are the
// client's own.
const (
	firstBackoff = 5 * time.Second
	maxBackoff   = time.Minute
)

// send makes the request, paced, and returns the body of a 200. When Amazon
// answers 429 it waits, for as long as a Retry-After header says or for a
// time of its own, and tries again, for as long as the client's patience and
// ctx allow. Nothing else is tried twice.
func (c *Client) send(ctx context.Context, r request) ([]byte, error) {
	sent, err := json.Marshal(r.body)
	if err != nil {
		return nil, fmt.Errorf("amazongames: %s: %w", r.call, err)
	}
	pace := c.pacers[r.service]
	var waited time.Duration
	for try := 0; ; try++ {
		if err := c.sleep(ctx, pace.reserve(c.now())); err != nil {
			return nil, fmt.Errorf("amazongames: %s: %w", r.call, err)
		}
		status, header, body, err := c.roundTrip(ctx, r, sent)
		if err != nil {
			return nil, err
		}
		if status == http.StatusOK {
			return body, nil
		}
		answer := answerError(r, status, header, body)
		if status != http.StatusTooManyRequests {
			return nil, answer
		}

		said := retryAfter(header, c.now())
		wait := said
		if wait <= 0 {
			wait = min(firstBackoff<<min(try, 10), maxBackoff)
		}
		limit := &RateLimitError{Service: r.service, Call: r.call, Waited: waited, RetryAfter: said, Answer: answer}
		if waited+wait > c.patience {
			return nil, limit
		}
		// While this request waits, the service is held back for the
		// client's other calls too.
		pace.hold(c.now().Add(wait))
		if err := c.sleep(ctx, wait); err != nil {
			limit.Cause = err
			return nil, limit
		}
		waited += wait
	}
}

// roundTrip makes the request once.
func (c *Client) roundTrip(ctx context.Context, r request, sent []byte) (int, http.Header, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.url, bytes.NewReader(sent))
	if err != nil {
		return 0, nil, nil, fmt.Errorf("amazongames: %s: %w", r.call, err)
	}
	for name, values := range r.header {
		req.Header[name] = values
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return 0, nil, nil, transportError(ctx, r, err)
	}
	body, err := io.ReadAll(resp.Body)
	if cerr := resp.Body.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return 0, nil, nil, transportError(ctx, r, err)
	}
	return resp.StatusCode, resp.Header, body, nil
}

// transportError turns a failure to get an answer into what the caller sees.
func transportError(ctx context.Context, r request, err error) error {
	if ue, ok := errors.AsType[*url.Error](err); ok {
		err = ue.Err
	}
	if ctx.Err() != nil {
		return fmt.Errorf("amazongames: %s: %w", r.call, ctx.Err())
	}
	return &UnreachableError{Service: r.service, Call: r.call, Err: err}
}

// bodyStart is how much of an answer that is not a success is kept in an
// [Error].
const bodyStart = 300

// answerError describes an answer that is not a success.
func answerError(r request, status int, header http.Header, body []byte) *Error {
	e := &Error{
		Service: r.service, Call: r.call, Status: status, ContentType: header.Get("Content-Type"),
		kind: r.statuses[status],
	}
	// Only a refusal or a failure is kept: any other answer may be a success
	// the client does not know, which may hold tokens.
	if status < http.StatusBadRequest {
		return e
	}
	e.Body = string(body[:min(len(body), bodyStart)])
	// The sign-in service's error document: registering and signing out say
	// it under response.error, renewing at the top as well. The library
	// service names its refusal in __type.
	var doc struct {
		Type             string `json:"__type"`
		Error            any    `json:"error"`
		ErrorDescription any    `json:"error_description"`
		Response         struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		} `json:"response"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return e
	}
	e.Code, e.Message = doc.Response.Error.Code, doc.Response.Error.Message
	if e.Code == "" {
		e.Code, _ = doc.Error.(string)
		e.Message, _ = doc.ErrorDescription.(string)
	}
	if e.Code == "" {
		e.Code = doc.Type
	}
	if status == http.StatusBadRequest && e.kind == "" {
		e.kind = r.refusals[e.Code]
	}
	return e
}

// retryAfter reads how long Amazon says to wait from a Retry-After header: a
// number of seconds or a date. It returns zero when the answer has none.
func retryAfter(header http.Header, now time.Time) time.Duration {
	v := strings.TrimSpace(header.Get("Retry-After"))
	if v == "" {
		return 0
	}
	if secs, err := strconv.Atoi(v); err == nil {
		return max(time.Duration(secs)*time.Second, 0)
	}
	if t, err := http.ParseTime(v); err == nil {
		return max(t.Sub(now), 0)
	}
	return 0
}

// decode reads a 200's body into v. What it could not read is not put in the
// error: it may hold tokens.
func decode(r request, body []byte, v any) error {
	if err := json.Unmarshal(body, v); err != nil {
		if _, ok := errors.AsType[*json.SyntaxError](err); ok {
			err = errors.New("it is not JSON")
		}
		return unreadable(r, err)
	}
	return nil
}

// unreadable is a 200 the client could not read as what the call expects.
func unreadable(r request, why error) *Error {
	return &Error{Service: r.service, Call: r.call, Status: http.StatusOK, Err: why}
}

// seconds is a number of seconds as Amazon gives it: a number in one answer
// and the same number as text in another.
type seconds int64

func (s *seconds) UnmarshalJSON(b []byte) error {
	text := string(b)
	if unquoted, err := strconv.Unquote(text); err == nil {
		text = unquoted
	}
	n, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		return errors.New("a number of seconds is not a whole number")
	}
	*s = seconds(n)
	return nil
}

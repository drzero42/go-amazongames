package amazongames

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

// renewed is the least of an answer to renewing that the client accepts.
const renewed = `{"access_token":"Atna|access-2","expires_in":3600}`

func TestNewNeedsAnHTTPClient(t *testing.T) {
	if _, err := New(nil); err == nil {
		t.Error("New made a client without an *http.Client")
	}
}

func TestARateLimitIsWaitedOut(t *testing.T) {
	answers := 0
	c, f := newFake(t, func(w http.ResponseWriter, _ received) {
		answers++
		if answers <= 2 {
			w.Header().Set("Retry-After", "7")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		answer(w, http.StatusOK, renewed)
	})

	got, err := c.Renew(context.Background(), testSignIn())
	if err != nil {
		t.Fatal(err)
	}

	if got.AccessToken != "Atna|access-2" {
		t.Errorf("the access token is %q", got.AccessToken)
	}
	if want := []time.Duration{7 * time.Second, 7 * time.Second}; !reflect.DeepEqual(f.waited(), want) {
		t.Errorf("the client waited %v, want %v", f.waited(), want)
	}
	if want := testNow.Add(14*time.Second + time.Hour); !got.ExpiresAt.Equal(want) {
		t.Errorf("the access token runs out at %s, want an hour after the answer, %s", got.ExpiresAt, want)
	}
}

func TestARateLimitWithoutRetryAfterIsWaitedOutLongerEachTime(t *testing.T) {
	answers := 0
	c, f := newFake(t, func(w http.ResponseWriter, _ received) {
		answers++
		if answers <= 3 {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		answer(w, http.StatusOK, renewed)
	})

	if _, err := c.Renew(context.Background(), testSignIn()); err != nil {
		t.Fatal(err)
	}

	if want := []time.Duration{5 * time.Second, 10 * time.Second, 20 * time.Second}; !reflect.DeepEqual(f.waited(), want) {
		t.Errorf("the client waited %v, want %v", f.waited(), want)
	}
}

func TestARateLimitBeyondThePatienceFailsTheCall(t *testing.T) {
	c, f := newFake(t, func(w http.ResponseWriter, _ received) {
		w.Header().Set("Retry-After", "20")
		w.WriteHeader(http.StatusTooManyRequests)
	}, WithRateLimitPatience(30*time.Second))

	_, err := c.Renew(context.Background(), testSignIn())

	checkKind(t, err, ErrRateLimited)
	limit, ok := errors.AsType[*RateLimitError](err)
	if !ok {
		t.Fatalf("the error is no *RateLimitError: %v", err)
	}
	if limit.Waited != 20*time.Second || limit.RetryAfter != 20*time.Second {
		t.Errorf("waited %s and was told to wait %s, want 20s for both", limit.Waited, limit.RetryAfter)
	}
	if limit.Answer == nil || limit.Answer.Status != http.StatusTooManyRequests {
		t.Errorf("the error does not carry the answer: %+v", limit.Answer)
	}
	if n := len(f.seen()); n != 2 {
		t.Errorf("%d requests were sent, want 2", n)
	}
}

func TestNoPatienceFailsARateLimitAtOnce(t *testing.T) {
	c, f := newFake(t, func(w http.ResponseWriter, _ received) {
		w.WriteHeader(http.StatusTooManyRequests)
	}, WithRateLimitPatience(0))

	_, err := c.Renew(context.Background(), testSignIn())

	checkKind(t, err, ErrRateLimited)
	if n := len(f.seen()); n != 1 {
		t.Errorf("%d requests were sent, want 1", n)
	}
	if len(f.waited()) != 0 {
		t.Errorf("the client waited %v, want no waiting", f.waited())
	}
}

func TestACancelledContextEndsTheWaitForARateLimit(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	c, f := newFake(t, func(w http.ResponseWriter, _ received) {
		w.Header().Set("Retry-After", "7")
		w.WriteHeader(http.StatusTooManyRequests)
	})
	// The caller gives up while the client waits.
	c.sleep = func(ctx context.Context, d time.Duration) error {
		if d > 0 {
			cancel()
		}
		return ctx.Err()
	}

	_, err := c.Renew(ctx, testSignIn())

	if !errors.Is(err, ErrRateLimited) || !errors.Is(err, context.Canceled) {
		t.Errorf("the error is %v, want a rate limit that the cancelled context ended", err)
	}
	if n := len(f.seen()); n != 1 {
		t.Errorf("%d requests were sent, want 1", n)
	}
}

func TestAGivenUpRateLimitDoesNotHoldTheNextCallBack(t *testing.T) {
	answers := 0
	c, f := newFake(t, func(w http.ResponseWriter, _ received) {
		answers++
		if answers == 1 {
			w.Header().Set("Retry-After", "600")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		answer(w, http.StatusOK, renewed)
	})

	_, err := c.Renew(context.Background(), testSignIn())
	checkKind(t, err, ErrRateLimited)
	if _, err := c.Renew(context.Background(), testSignIn()); err != nil {
		t.Fatal(err)
	}

	if len(f.waited()) != 0 {
		t.Errorf("the client waited %v, want no waiting", f.waited())
	}
}

func TestAnAnswerThatIsNoRefusalIsNotKept(t *testing.T) {
	c, _ := newFake(t, func(w http.ResponseWriter, _ received) { answer(w, http.StatusCreated, renewed) })

	_, err := c.Renew(context.Background(), testSignIn())

	checkKind(t, err, ErrUnexpectedAnswer)
	if strings.Contains(err.Error(), "access-2") {
		t.Errorf("the error holds the access token: %v", err)
	}
}

func TestARefusalIsReadWhateverElseTheAnswerHolds(t *testing.T) {
	c, _ := newFake(t, func(w http.ResponseWriter, _ received) {
		answer(w, http.StatusBadRequest, `{"error":{"odd":true},"response":{"error":{"code":"InvalidValue","message":"m"}}}`)
	})

	_, err := c.Renew(context.Background(), testSignIn())

	checkKind(t, err, ErrSignInAgain)
}

func TestOnlyARateLimitIsTriedAgain(t *testing.T) {
	for _, status := range []int{http.StatusInternalServerError, http.StatusBadGateway, http.StatusServiceUnavailable} {
		c, f := newFake(t, func(w http.ResponseWriter, _ received) { w.WriteHeader(status) })

		_, err := c.Renew(context.Background(), testSignIn())

		checkKind(t, err, ErrUnexpectedAnswer)
		if n := len(f.seen()); n != 1 {
			t.Errorf("after a %d, %d requests were sent, want 1", status, n)
		}
	}
}

func TestAnUnexpectedAnswerSaysWhatAmazonSent(t *testing.T) {
	c, _ := newFake(t, func(w http.ResponseWriter, _ received) {
		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("<html>" + strings.Repeat("x", 1000)))
	})

	_, err := c.Renew(context.Background(), testSignIn())

	answered, ok := errors.AsType[*Error](err)
	if !ok {
		t.Fatalf("the error is no *Error: %v", err)
	}
	if answered.Service != ServiceSignIn || answered.Status != http.StatusServiceUnavailable || answered.ContentType != "text/html" {
		t.Errorf("the error says %s answered %d with %q", answered.Service, answered.Status, answered.ContentType)
	}
	if !strings.HasPrefix(answered.Body, "<html>x") || len(answered.Body) != 300 {
		t.Errorf("the error keeps %d characters of the answer, want its first 300", len(answered.Body))
	}
	if !strings.Contains(err.Error(), "503") {
		t.Errorf("the error does not name the status: %v", err)
	}
}

func TestARefusalSaysWhatAmazonSaid(t *testing.T) {
	c, _ := newFake(t, func(w http.ResponseWriter, _ received) { answer(w, http.StatusBadRequest, refusedRefreshToken) })

	_, err := c.Renew(context.Background(), testSignIn())

	answered, ok := errors.AsType[*Error](err)
	if !ok {
		t.Fatalf("the error is no *Error: %v", err)
	}
	if answered.Status != http.StatusBadRequest || answered.Code != "InvalidValue" ||
		answered.Message != "The request has an invalid parameter : source_token" {
		t.Errorf("the error says %d %q %q", answered.Status, answered.Code, answered.Message)
	}
}

func TestAmazonOutOfReach(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	c, err := New(srv.Client(), WithEndpoints(Endpoints{SignIn: srv.URL}))
	if err != nil {
		t.Fatal(err)
	}

	_, err = c.Renew(context.Background(), testSignIn())

	checkKind(t, err, ErrUnreachable)
	if strings.Contains(err.Error(), "refresh-1") {
		t.Errorf("the error holds the refresh token: %v", err)
	}
}

func TestACancelledContextIsNotAmazonOutOfReach(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	c, f := newFake(t, func(w http.ResponseWriter, _ received) { answer(w, http.StatusOK, renewed) })

	_, err := c.Renew(ctx, testSignIn())

	if !errors.Is(err, context.Canceled) || errors.Is(err, ErrUnreachable) {
		t.Errorf("the error is %v, want the context's own", err)
	}
	if n := len(f.seen()); n != 0 {
		t.Errorf("%d requests were sent, want none", n)
	}
}

func TestRequestsArePaced(t *testing.T) {
	for _, tc := range []struct {
		name string
		opts []Option
		want []time.Duration
	}{
		{"as the caller chose", []Option{WithPace(ServiceSignIn, time.Second)}, []time.Duration{time.Second, time.Second}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, f := newFake(t, func(w http.ResponseWriter, _ received) { answer(w, http.StatusOK, renewed) }, tc.opts...)

			for range 3 {
				if _, err := c.Renew(context.Background(), testSignIn()); err != nil {
					t.Fatal(err)
				}
			}

			if !reflect.DeepEqual(f.waited(), tc.want) {
				t.Errorf("the client waited %v between three requests, want %v", f.waited(), tc.want)
			}
		})
	}
}

func TestTheDefaultPace(t *testing.T) {
	c, err := New(http.DefaultClient)
	if err != nil {
		t.Fatal(err)
	}
	c.pacers[ServiceSignIn].reserve(testNow)
	if got := c.pacers[ServiceSignIn].reserve(testNow); got != 150*time.Millisecond {
		t.Errorf("a second request at once waits %s, want 150ms", got)
	}
}

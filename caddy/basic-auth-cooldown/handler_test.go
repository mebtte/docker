package basicauthcooldown

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/caddyserver/caddy/v2"
	"github.com/caddyserver/caddy/v2/modules/caddyhttp"
)

const testChallenge = `Basic realm="test"`

func TestCooldownOnlyFollowsFailedVerification(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var verifications int
		h := &Handler{Duration: caddy.Duration(defaultCooldownDuration), authenticate: caddyhttp.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
			username, password, hasCredentials := r.BasicAuth()
			if hasCredentials {
				verifications++
				if username == "admin" && password == "correct" {
					return nil
				}
			}

			w.Header().Set("WWW-Authenticate", testChallenge)
			return caddyhttp.Error(http.StatusUnauthorized, nil)
		})}

		// Only a password check that fails should start the cooldown.
		missing := testRequest("192.0.2.1:1234", "", "")
		malformed := testRequest("192.0.2.1:1234", "", "")
		malformed.Header.Set("Authorization", "Basic invalid!")
		for _, request := range []*http.Request{missing, malformed} {
			result := serveTestRequest(h, request, testBackend)
			requireStatus(t, result, http.StatusUnauthorized)
			if result.header.Get("WWW-Authenticate") != testChallenge {
				t.Fatalf("missing Basic Auth challenge: %v", result.header)
			}
		}
		requireStatus(t, serveTestRequest(h, testRequest("192.0.2.1:1234", "admin", "correct"), testBackend), http.StatusNoContent)
		requireStatus(t, serveTestRequest(h, testRequest("192.0.2.1:1234", "wrong-user", "correct"), testBackend), http.StatusUnauthorized)
		if verifications != 2 {
			t.Fatalf("verified %d sets of credentials, want 2", verifications)
		}

		time.Sleep(time.Second)
		for _, password := range []string{"incorrect", "correct"} {
			// Reconnecting from a different source port does not bypass the same IP's cooldown.
			result := serveTestRequest(h, testRequest("192.0.2.1:2345", "admin", password), testBackend)
			requireStatus(t, result, http.StatusTooManyRequests)
			if result.header.Get("Retry-After") != "2" {
				t.Fatalf("Retry-After = %q, want 2", result.header.Get("Retry-After"))
			}
		}
		for _, request := range []*http.Request{missing, malformed} {
			requireStatus(t, serveTestRequest(h, request, testBackend), http.StatusUnauthorized)
		}
		if verifications != 2 {
			t.Fatalf("cooldown performed additional password checks: got %d total checks, want 2", verifications)
		}

		requireStatus(t, serveTestRequest(h, testRequest("192.0.2.2:1234", "admin", "correct"), testBackend), http.StatusNoContent)
		// Requests rejected during cooldown must not move the original deadline.
		time.Sleep(2 * time.Second)
		requireStatus(t, serveTestRequest(h, testRequest("192.0.2.1:1234", "admin", "correct"), testBackend), http.StatusNoContent)
	})
}

func TestConcurrentAttemptWaitsForVerificationResult(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		started := make(chan struct{})
		release := make(chan struct{})
		var verifications atomic.Int32
		h := &Handler{Duration: caddy.Duration(defaultCooldownDuration), authenticate: caddyhttp.HandlerFunc(func(http.ResponseWriter, *http.Request) error {
			if verifications.Add(1) == 1 {
				close(started)
				<-release
			}
			return caddyhttp.Error(http.StatusUnauthorized, nil)
		})}

		first := serveTestRequestAsync(h, testRequest("192.0.2.1:1234", "admin", "incorrect"), testBackend)
		<-started
		second := serveTestRequestAsync(h, testRequest("192.0.2.1:2345", "admin", "incorrect"), testBackend)
		synctest.Wait()
		select {
		case result := <-second:
			close(release)
			t.Fatalf("second request completed during the first verification: status = %d", result.status)
		default:
		}
		close(release)

		requireStatus(t, <-first, http.StatusUnauthorized)
		requireStatus(t, <-second, http.StatusTooManyRequests)
		if got := verifications.Load(); got != 1 {
			t.Fatalf("verified %d simultaneous guesses, want 1", got)
		}
	})
}

func TestCooldownUsesCaddyClientIP(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := &Handler{Duration: caddy.Duration(defaultCooldownDuration), authenticate: caddyhttp.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) error {
			_, password, _ := r.BasicAuth()
			if password == "correct" {
				return nil
			}
			return caddyhttp.Error(http.StatusUnauthorized, nil)
		})}

		first := testProxiedRequest("192.0.2.1", "incorrect")
		sameClient := testProxiedRequest("192.0.2.1", "correct")
		otherClient := testProxiedRequest("192.0.2.2", "correct")

		requireStatus(t, serveTestRequest(h, first, testBackend), http.StatusUnauthorized)
		requireStatus(t, serveTestRequest(h, sameClient, testBackend), http.StatusTooManyRequests)
		requireStatus(t, serveTestRequest(h, otherClient, testBackend), http.StatusNoContent)
	})
}

func TestAuthenticatedRequestsDoNotWaitForBackend(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		backendStarted := make(chan struct{})
		finishBackend := make(chan struct{})
		h := &Handler{Duration: caddy.Duration(defaultCooldownDuration), authenticate: caddyhttp.HandlerFunc(func(http.ResponseWriter, *http.Request) error {
			return nil
		})}

		// A backend may keep serving the first request while other resources authenticate.
		slowBackend := caddyhttp.HandlerFunc(func(http.ResponseWriter, *http.Request) error {
			close(backendStarted)
			<-finishBackend
			return caddyhttp.Error(http.StatusUnauthorized, nil)
		})
		first := serveTestRequestAsync(h, testRequest("192.0.2.1:1234", "admin", "correct"), slowBackend)
		<-backendStarted
		second := serveTestRequestAsync(h, testRequest("192.0.2.1:2345", "admin", "correct"), testBackend)
		synctest.Wait()

		var secondResult testResponse
		select {
		case secondResult = <-second:
		default:
			close(finishBackend)
			t.Fatal("second request was blocked while the first was in the backend")
		}
		close(finishBackend)
		requireStatus(t, secondResult, http.StatusNoContent)
		requireStatus(t, <-first, http.StatusUnauthorized)
		// The backend's 401 is distinct from a failed password check.
		requireStatus(t, serveTestRequest(h, testRequest("192.0.2.1:1234", "admin", "correct"), testBackend), http.StatusNoContent)
	})
}

func TestConfiguredCooldownDuration(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const duration = 1500 * time.Millisecond
		h := &Handler{
			Duration: caddy.Duration(duration),
			authenticate: caddyhttp.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) error {
				_, password, _ := r.BasicAuth()
				if password == "correct" {
					return nil
				}
				return caddyhttp.Error(http.StatusUnauthorized, nil)
			}),
		}
		const ip = "192.0.2.1:1234"
		requireStatus(t, serveTestRequest(h, testRequest(ip, "admin", "wrong"), testBackend), http.StatusUnauthorized)
		result := serveTestRequest(h, testRequest(ip, "admin", "correct"), testBackend)
		requireStatus(t, result, http.StatusTooManyRequests)
		if result.header.Get("Retry-After") != "2" {
			t.Fatalf("Retry-After = %q, want 2", result.header.Get("Retry-After"))
		}
		time.Sleep(duration)
		requireStatus(t, serveTestRequest(h, testRequest(ip, "admin", "correct"), testBackend), http.StatusNoContent)
	})
}

func testRequest(remote, user, password string) *http.Request {
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.RemoteAddr = remote
	if user != "" {
		request.SetBasicAuth(user, password)
	}
	return request
}

func testProxiedRequest(ip, password string) *http.Request {
	request := testRequest("203.0.113.1:1234", "admin", password)
	// Caddy stores the client IP after resolving its trusted proxies.
	vars := map[string]any{caddyhttp.ClientIPVarKey: ip}
	return request.WithContext(context.WithValue(request.Context(), caddyhttp.VarsCtxKey, vars))
}

var testBackend = caddyhttp.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) error {
	w.WriteHeader(http.StatusNoContent)
	return nil
})

type testResponse struct {
	status int
	header http.Header
	err    error
}

func serveTestRequest(h *Handler, request *http.Request, next caddyhttp.Handler) testResponse {
	w := httptest.NewRecorder()
	err := h.ServeHTTP(w, request, next)
	status := w.Code
	if err != nil {
		var httpError caddyhttp.HandlerError
		status = 0
		if errors.As(err, &httpError) {
			status = httpError.StatusCode
		}
	}
	return testResponse{status: status, header: w.Result().Header, err: err}
}

func serveTestRequestAsync(h *Handler, request *http.Request, next caddyhttp.Handler) <-chan testResponse {
	result := make(chan testResponse, 1)
	go func() { result <- serveTestRequest(h, request, next) }()
	return result
}

func requireStatus(t *testing.T, result testResponse, status int) {
	t.Helper()
	if result.status != status {
		t.Fatalf("status = %d, want %d (handler error: %v)", result.status, status, result.err)
	}
}

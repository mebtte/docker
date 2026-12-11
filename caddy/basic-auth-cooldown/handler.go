package basicauthcooldown

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"time"

	"github.com/caddyserver/caddy/v2"
	"github.com/caddyserver/caddy/v2/modules/caddyhttp"
	"github.com/caddyserver/caddy/v2/modules/caddyhttp/caddyauth"
)

const basicProvider = "http_basic"

// Handler pauses Basic Auth attempts from a client IP after a failed attempt.
type Handler struct {
	Duration  caddy.Duration           `json:"duration,omitempty"`
	BasicAuth *caddyauth.HTTPBasicAuth `json:"basic_auth,omitempty"`

	authenticate caddyhttp.Handler
	cooldowns    cooldownStore
}

func init() {
	caddy.RegisterModule(new(Handler))
}

// CaddyModule registers the Basic Auth cooldown middleware.
func (*Handler) CaddyModule() caddy.ModuleInfo {
	return caddy.ModuleInfo{
		ID:  "http.handlers.basic_auth_cooldown",
		New: func() caddy.Module { return new(Handler) },
	}
}

// Provision sets up Caddy's own Basic Auth provider.
func (h *Handler) Provision(ctx caddy.Context) error {
	if h.BasicAuth == nil {
		return errors.New("standalone basic_auth_cooldown requires the caddyfile-cooldown adapter")
	}
	if len(h.BasicAuth.AccountList) == 0 {
		return errors.New("basic_auth_cooldown requires at least one Basic Auth account")
	}
	if h.Duration < 0 {
		return errors.New("basic_auth_cooldown duration must be positive")
	}
	if h.Duration == 0 {
		h.Duration = caddy.Duration(defaultCooldownDuration)
	}
	provider, err := json.Marshal(h.BasicAuth)
	if err != nil {
		return fmt.Errorf("marshal Basic Auth provider: %w", err)
	}
	auth := caddyauth.Authentication{ProvidersRaw: caddy.ModuleMap{basicProvider: provider}}
	if err := auth.Provision(ctx); err != nil {
		return fmt.Errorf("provision Basic Auth provider: %w", err)
	}
	// Run authentication on its own so backend errors never affect the cooldown.
	h.authenticate = caddyhttp.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return auth.ServeHTTP(w, r, caddyhttp.HandlerFunc(func(http.ResponseWriter, *http.Request) error {
			return nil
		}))
	})
	return nil
}

// ServeHTTP enforces the cooldown before checking a supplied password.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request, next caddyhttp.Handler) error {
	if h.authenticate == nil {
		return caddyhttp.Error(http.StatusInternalServerError, errors.New("Basic Auth provider is unavailable"))
	}
	// Preserve Caddy's challenge for requests with no parseable Basic credentials.
	if _, _, supplied := r.BasicAuth(); !supplied {
		return h.authenticate.ServeHTTP(w, r)
	}
	client := clientIP(r)
	state, remaining, err := h.cooldowns.begin(r.Context(), client)
	if err != nil {
		return err
	}
	if remaining > 0 {
		seconds := remaining / time.Second
		if remaining%time.Second != 0 {
			seconds++
		}
		w.Header().Set("Retry-After", strconv.FormatInt(int64(seconds), 10))
		return caddyhttp.Error(http.StatusTooManyRequests, nil)
	}
	if err := h.verify(w, r, client, state); err != nil {
		return err
	}
	return next.ServeHTTP(w, r)
}

func (h *Handler) verify(w http.ResponseWriter, r *http.Request, client string, state *clientState) (err error) {
	defer func() {
		var authErr caddyhttp.HandlerError
		failed := errors.As(err, &authErr) && authErr.StatusCode == http.StatusUnauthorized
		h.cooldowns.finish(client, state, failed, time.Duration(h.Duration))
	}()
	return h.authenticate.ServeHTTP(w, r)
}

func clientIP(r *http.Request) string {
	// Caddy already applies its trusted_proxies policy to this request variable.
	client, _ := caddyhttp.GetVar(r.Context(), caddyhttp.ClientIPVarKey).(string)
	if addr, err := netip.ParseAddr(client); err == nil {
		return addr.WithZone("").Unmap().String()
	}
	remote, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		remote = r.RemoteAddr
	}
	if addr, err := netip.ParseAddr(remote); err == nil {
		return addr.WithZone("").Unmap().String()
	}
	return "unknown"
}

var (
	_ caddy.Provisioner           = (*Handler)(nil)
	_ caddyhttp.MiddlewareHandler = (*Handler)(nil)
)

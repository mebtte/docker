package basicauthcooldown

import (
	"encoding/json"

	"github.com/caddyserver/caddy/v2"
	"github.com/caddyserver/caddy/v2/caddyconfig/httpcaddyfile"
	"github.com/caddyserver/caddy/v2/modules/caddyhttp"
	"github.com/caddyserver/caddy/v2/modules/caddyhttp/caddyauth"
)

func init() {
	httpcaddyfile.RegisterHandlerDirective("basic_auth_cooldown", parseCaddyfile)
	httpcaddyfile.RegisterDirectiveOrder("basic_auth_cooldown", "before", "basic_auth")
}

func parseCaddyfile(h httpcaddyfile.Helper) (caddyhttp.MiddlewareHandler, error) {
	h.Next()
	if h.NextArg() {
		duration, err := caddy.ParseDuration(h.Val())
		if err != nil || duration <= 0 {
			return nil, h.Err("basic_auth_cooldown requires a positive duration, such as 3s")
		}
		if h.NextArg() || h.NextBlock(0) {
			return nil, h.ArgErr()
		}
		// The image's adapter associates this declaration with Basic Auth in the same block.
		return &Handler{Duration: caddy.Duration(duration)}, nil
	}

	// Keep accepting the previous nested form with its original default duration.
	const expected = "basic_auth_cooldown requires a duration or exactly one nested basic_auth block without a matcher"
	if !h.NextBlock(0) || h.Val() != "basic_auth" {
		return nil, h.Err(expected)
	}
	h.NextSegment()
	if h.NextBlock(0) {
		return nil, h.Err(expected)
	}
	h.Reset()

	// Reuse the built-in directive parser for hashes, realms, and accounts.
	parsed, err := httpcaddyfile.ParseSegmentAsSubroute(h)
	if err != nil {
		return nil, err
	}
	subroute, ok := parsed.(*caddyhttp.Subroute)
	if !ok || len(subroute.Routes) != 1 {
		return nil, h.Err(expected)
	}
	route := subroute.Routes[0]
	if len(route.MatcherSetsRaw) != 0 || len(route.HandlersRaw) != 1 {
		return nil, h.Err(expected)
	}
	var auth struct {
		Handler   string          `json:"handler"`
		Providers caddy.ModuleMap `json:"providers"`
	}
	if err := json.Unmarshal(route.HandlersRaw[0], &auth); err != nil {
		return nil, h.WrapErr(err)
	}
	provider, ok := auth.Providers[basicProvider]
	if auth.Handler != "authentication" || !ok || len(auth.Providers) != 1 {
		return nil, h.Err(expected)
	}
	var basic caddyauth.HTTPBasicAuth
	if err := json.Unmarshal(provider, &basic); err != nil {
		return nil, h.WrapErr(err)
	}
	if len(basic.AccountList) == 0 {
		return nil, h.Err("basic_auth_cooldown requires at least one Basic Auth account")
	}
	return &Handler{BasicAuth: &basic}, nil
}

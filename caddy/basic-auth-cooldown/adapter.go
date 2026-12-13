package basicauthcooldown

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/caddyserver/caddy/v2/caddyconfig"
)

const cooldownDirective = "basic_auth_cooldown"

type cooldownAdapter struct{}

// Keep the other fields in Caddy's adapted configuration, including numbers and module options.
type configObject = map[string]any

func init() {
	caddyconfig.RegisterAdapter("caddyfile-cooldown", cooldownAdapter{})
}

func (cooldownAdapter) Adapt(body []byte, options map[string]any) ([]byte, []caddyconfig.Warning, error) {
	adapted, warnings, err := caddyconfig.GetAdapter("caddyfile").Adapt(body, options)
	if err != nil {
		return nil, warnings, err
	}

	decoder := json.NewDecoder(bytes.NewReader(adapted))
	decoder.UseNumber()
	var config configObject
	if err := decoder.Decode(&config); err != nil {
		return nil, warnings, err
	}
	apps := object(config["apps"])
	httpApp := object(apps["http"])

	changed := false
	for name, value := range object(httpApp["servers"]) {
		updated, err := rewriteRouteContainer(object(value), nil)
		if err != nil {
			return nil, warnings, fmt.Errorf("server %s: %w", name, err)
		}
		changed = changed || updated
	}
	if !changed {
		return adapted, warnings, nil
	}

	updated, err := json.Marshal(config)
	return updated, warnings, err
}

func rewriteRouteContainer(container configObject, inherited []configObject) (bool, error) {
	routes, _ := container["routes"].([]any)
	result, changed, err := rewriteRoutes(routes, inherited)
	if err != nil {
		return false, err
	}
	if changed {
		container["routes"] = result
	}
	// Error handlers and named routes are separate entry points.
	if errorRoutes := object(container["errors"]); errorRoutes != nil {
		updated, err := rewriteRouteContainer(errorRoutes, nil)
		if err != nil {
			return false, fmt.Errorf("error routes: %w", err)
		}
		changed = changed || updated
	}
	for name, route := range object(container["named_routes"]) {
		_, updated, err := rewriteRoutes([]any{route}, nil)
		if err != nil {
			return false, fmt.Errorf("named route %q: %w", name, err)
		}
		changed = changed || updated
	}
	return changed, nil
}

func rewriteRoutes(routes []any, inherited []configObject) ([]any, bool, error) {
	var cooldowns, authentications []handlerPosition
	var defaults, subroutes []configObject
	// Collect the whole block first: a declaration can follow its subroutes.
	for routeIndex, raw := range routes {
		route := object(raw)
		for handlerIndex, value := range routeHandlers(route) {
			handler := object(value)
			position := handlerPosition{route: routeIndex, index: handlerIndex}
			switch {
			case handler["handler"] == "subroute":
				subroutes = append(subroutes, handler)
			case isCooldownDeclaration(value):
				cooldowns = append(cooldowns, position)
				// Inherit only routes with "handle" alone, never a matcher or group.
				if len(route) == 1 {
					defaults = append(defaults, handler)
				}
			case basicAuthProvider(handler) != nil:
				authentications = append(authentications, position)
			}
		}
	}
	if err := pairBasicAuth(routes, cooldowns, authentications, inherited); err != nil {
		return nil, false, err
	}
	changed := len(inherited) > 0 && len(authentications) > 0
	if len(defaults) == 0 {
		defaults = inherited
	}
	for _, child := range subroutes {
		updated, err := rewriteRouteContainer(child, defaults)
		if err != nil {
			return nil, false, fmt.Errorf("subroute: %w", err)
		}
		changed = changed || updated
	}
	if len(cooldowns) > 0 {
		return slices.DeleteFunc(routes, removeCooldownDeclarations), true, nil
	}
	return routes, changed, nil
}

func isCooldownDeclaration(value any) bool {
	handler := object(value)
	return handler["handler"] == cooldownDirective && handler["basic_auth"] == nil
}

func removeCooldownDeclarations(value any) bool {
	route := object(value)
	handlers := routeHandlers(route)
	filtered := slices.DeleteFunc(handlers, isCooldownDeclaration)
	if len(filtered) == len(handlers) {
		return false
	}
	if len(filtered) > 0 {
		route["handle"] = filtered
		return false
	}
	delete(route, "handle")
	// Keep controls such as group or terminal even when the declaration was the only handler.
	return len(route) == 0 || (len(route) == 1 && route["match"] != nil)
}

func routeHandlers(route configObject) []any {
	handlers, _ := route["handle"].([]any)
	return handlers
}

func object(value any) configObject {
	obj, _ := value.(configObject)
	return obj
}

var _ caddyconfig.Adapter = cooldownAdapter{}

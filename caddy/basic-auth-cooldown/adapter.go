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
		updated, err := rewriteRouteContainer(object(value))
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

func rewriteRouteContainer(container configObject) (bool, error) {
	routes, _ := container["routes"].([]any)
	result, changed, err := rewriteRoutes(routes)
	if err != nil {
		return false, err
	}
	if changed {
		container["routes"] = result
	}
	if errorRoutes := object(container["errors"]); errorRoutes != nil {
		updated, err := rewriteRouteContainer(errorRoutes)
		if err != nil {
			return false, fmt.Errorf("error routes: %w", err)
		}
		changed = changed || updated
	}
	for name, route := range object(container["named_routes"]) {
		_, updated, err := rewriteRoutes([]any{route})
		if err != nil {
			return false, fmt.Errorf("named route %q: %w", name, err)
		}
		changed = changed || updated
	}
	return changed, nil
}

func rewriteRoutes(routes []any) ([]any, bool, error) {
	var cooldowns, authentications []handlerPosition
	changed := false
	for routeIndex, route := range routes {
		for handlerIndex, value := range routeHandlers(object(route)) {
			handler := object(value)
			position := handlerPosition{route: routeIndex, index: handlerIndex}
			switch {
			case handler["handler"] == "subroute":
				updated, err := rewriteRouteContainer(handler)
				if err != nil {
					return nil, false, fmt.Errorf("subroute: %w", err)
				}
				changed = changed || updated
			case isCooldownDeclaration(value):
				cooldowns = append(cooldowns, position)
			case basicAuthProvider(handler) != nil:
				authentications = append(authentications, position)
			}
		}
	}
	if len(cooldowns) == 0 {
		return routes, changed, nil
	}
	if err := pairBasicAuth(routes, cooldowns, authentications); err != nil {
		return nil, false, err
	}
	return slices.DeleteFunc(routes, removeCooldownDeclarations), true, nil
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

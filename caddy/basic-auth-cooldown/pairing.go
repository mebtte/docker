package basicauthcooldown

import (
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
)

type handlerPosition struct {
	route int
	index int
}

func pairBasicAuth(routes []any, cooldowns, authentications []handlerPosition, inherited []configObject) error {
	if len(authentications) == 0 || (len(cooldowns) == 0 && len(inherited) == 0) {
		return nil
	}
	paired := make(map[handlerPosition][]configObject, len(cooldowns))
	for _, cooldown := range cooldowns {
		auth, err := findBasicAuth(routes, cooldown, authentications)
		if err != nil {
			return err
		}
		marker := object(routeHandlers(object(routes[cooldown.route]))[cooldown.index])
		paired[auth] = append(paired[auth], marker)
	}
	for _, auth := range authentications {
		// Prefer a local declaration. Check conflicting defaults only when used.
		markers := paired[auth]
		if len(markers) == 0 {
			markers = inherited
		}
		if len(markers) == 0 {
			continue
		}
		if len(markers) > 1 {
			return fmt.Errorf("multiple %s directives target the same basic_auth", cooldownDirective)
		}
		if err := wrapBasicAuth(markers[0], routeHandlers(object(routes[auth.route])), auth.index); err != nil {
			return err
		}
	}
	return nil
}

func findBasicAuth(routes []any, cooldown handlerPosition, authentications []handlerPosition) (handlerPosition, error) {
	markerRoute := object(routes[cooldown.route])
	var selected handlerPosition
	found := false
	for _, auth := range authentications {
		if auth.route != cooldown.route && !sameAuthScope(markerRoute, object(routes[auth.route])) {
			continue
		}
		if found {
			return handlerPosition{}, fmt.Errorf("%s cannot pair with multiple basic_auth directives in the same block", cooldownDirective)
		}
		selected, found = auth, true
	}
	if !found {
		return handlerPosition{}, fmt.Errorf("%s route must be unscoped or match a basic_auth route in the same block", cooldownDirective)
	}
	return selected, nil
}

func wrapBasicAuth(marker configObject, handlers []any, index int) error {
	auth := object(handlers[index])
	provider := basicAuthProvider(auth)
	if provider == nil || len(object(auth["providers"])) != 1 {
		return fmt.Errorf("%s requires an authentication handler with just the http_basic provider", cooldownDirective)
	}
	duration, ok := marker["duration"].(json.Number)
	if !ok {
		return fmt.Errorf("%s requires a positive duration", cooldownDirective)
	}
	if nanos, err := duration.Int64(); err != nil || nanos <= 0 {
		return fmt.Errorf("%s requires a positive duration", cooldownDirective)
	}

	// Replace authentication where it already runs. Remove the declaration in a separate pass.
	wrapper := maps.Clone(marker)
	wrapper["basic_auth"] = provider
	handlers[index] = wrapper
	return nil
}

func basicAuthProvider(handler configObject) configObject {
	if handler["handler"] != "authentication" {
		return nil
	}
	return object(object(handler["providers"])[basicProvider])
}

func sameAuthScope(marker, auth configObject) bool {
	for key := range marker {
		if key != "handle" && key != "match" {
			return false
		}
	}
	matchers, _ := marker["match"].([]any)
	return len(matchers) == 0 || reflect.DeepEqual(marker["match"], auth["match"])
}

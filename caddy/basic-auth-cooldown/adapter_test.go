package basicauthcooldown

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/caddyserver/caddy/v2/caddyconfig"
)

const testBasicAuthBlock = "basic_auth {\n admin $2a$04$placeholder\n}\n"

func TestCooldownAdapterPairsNativeAuth(t *testing.T) {
	privateAuth := strings.Replace(testBasicAuthBlock, "basic_auth ", "basic_auth /private* ", 1)
	tests := []struct {
		name     string
		body     string
		matchers []any
		order    []string
	}{
		{
			name:  "merged route",
			body:  "basic_auth_cooldown 3s\n" + testBasicAuthBlock + "respond \"ok\"\n",
			order: []string{cooldownDirective, "static_response"},
		},
		{
			name:     "original path matcher inside handle",
			body:     "handle {\n basic_auth_cooldown 3s\n " + privateAuth + "respond \"ok\"\n}\n",
			matchers: []any{configObject{"path": []any{"/private*"}}},
			order:    []string{cooldownDirective, "static_response"},
		},
		{
			name:     "preserves a handler already consolidated with the marker",
			body:     "vars example before\n basic_auth_cooldown 3s\n " + privateAuth + "respond \"ok\"\n",
			matchers: []any{configObject{"path": []any{"/private*"}}},
			order:    []string{"vars", cooldownDirective, "static_response"},
		},
		{
			name:     "pairs forward across vars in a literal route",
			body:     "route {\n basic_auth_cooldown 3s\n vars example before\n " + privateAuth + "respond \"ok\"\n}\n",
			matchers: []any{configObject{"path": []any{"/private*"}}},
			order:    []string{"vars", cooldownDirective, "static_response"},
		},
		{
			name:     "pairs backward across vars and respond in a literal route",
			body:     "route {\n " + privateAuth + "vars example after\n respond \"ok\"\n basic_auth_cooldown 3s\n}\n",
			matchers: []any{configObject{"path": []any{"/private*"}}},
			order:    []string{cooldownDirective, "vars", "static_response"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			config := adaptTestSite(t, test.body)
			route := findHandlerRoute(config, cooldownDirective)
			if route == nil || findHandlerRoute(config, "authentication") != nil {
				t.Fatalf("expected a single cooldown wrapper to handle Basic Auth: %v", config)
			}
			matchers, _ := route["match"].([]any)
			if !reflect.DeepEqual(matchers, test.matchers) {
				t.Fatalf("route matchers = %v, want %v", matchers, test.matchers)
			}
			handler := findRouteHandler(route, cooldownDirective)
			if handler["duration"] != json.Number("3000000000") {
				t.Errorf("duration = %v, want 3s", handler["duration"])
			}
			if object(handler["basic_auth"]) == nil || findHandlerRoute(config, "static_response") == nil {
				t.Fatalf("auth provider or response handler missing: %v", config)
			}
			if got := adaptedHandlerOrder(config); !reflect.DeepEqual(got, test.order) {
				t.Fatalf("handler order = %v, want %v", got, test.order)
			}
		})
	}
}

func TestCooldownAdapterPreservesStockConfigWhenDisabled(t *testing.T) {
	for _, body := range []string{
		testBasicAuthBlock + "respond \"ok\"\n",
		"basic_auth_cooldown {\n" + testBasicAuthBlock + "}\n",
	} {
		input := testSite(body)
		stock, stockWarnings, err := caddyconfig.GetAdapter("caddyfile").Adapt(input, nil)
		if err != nil {
			t.Fatal(err)
		}
		adapted, warnings, err := caddyconfig.GetAdapter("caddyfile-cooldown").Adapt(input, nil)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(stock, adapted) || !reflect.DeepEqual(stockWarnings, warnings) {
			t.Fatalf("expected original stock configuration, got %s", adapted)
		}
	}
}

func TestCooldownAdapterIgnoresMissingBasicAuth(t *testing.T) {
	tests := []struct {
		name     string
		body     string
		responds bool
	}{
		{"standalone marker", "basic_auth_cooldown 3s\n", false},
		{"followed by a response", "basic_auth_cooldown 3s\nrespond \"public\"\n", true},
		{"nested in a route", "route {\n basic_auth_cooldown 3s\n respond \"public\"\n}\n", true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			config := adaptTestSite(t, test.body)
			if findHandlerRoute(config, cooldownDirective) != nil {
				t.Fatalf("unused cooldown handler remains: %v", config)
			}
			if (findHandlerRoute(config, "static_response") != nil) != test.responds {
				t.Fatalf("unexpected response handlers after adaptation: %v", config)
			}
		})
	}
}

func TestCooldownAdapterDoesNotPairAcrossSites(t *testing.T) {
	public := testSite("basic_auth_cooldown 3s\nrespond \"public\"\n")
	protected := "http://private.test {\n" + testBasicAuthBlock + "respond \"private\"\n}\n"
	config, _, err := caddyconfig.GetAdapter("caddyfile-cooldown").Adapt(append(public, protected...), nil)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(config, []byte(`"handler":"basic_auth_cooldown"`)) ||
		!bytes.Contains(config, []byte(`"handler":"authentication"`)) {
		t.Fatalf("expected only the private site's stock authentication: %s", config)
	}
}

func TestCooldownAdapterDoesNotPairAcrossSiblingRoutes(t *testing.T) {
	body := "route /public* {\n basic_auth_cooldown 3s\n respond \"public\"\n}\n" +
		"route /private* {\n " + testBasicAuthBlock + "respond \"private\"\n}\n"
	config := adaptTestSite(t, body)
	if findHandlerRoute(config, cooldownDirective) != nil ||
		findHandlerRoute(config, "authentication") == nil {
		t.Fatalf("expected only the private route's stock authentication: %v", config)
	}
}

func TestScopedCooldownStaysInItsBlock(t *testing.T) {
	config := adaptTestSite(t, "basic_auth_cooldown /private/* 3s\n"+
		"handle /other/* {\n "+testBasicAuthBlock+"respond 200\n}\n")
	if findHandlerRoute(config, cooldownDirective) != nil || findHandlerRoute(config, "authentication") == nil {
		t.Fatalf("a scoped declaration leaked to an unrelated subroute: %v", config)
	}
}

func TestLocalCooldownOverridesInheritedDefault(t *testing.T) {
	config := adaptTestSite(t, "basic_auth_cooldown 3s\n"+
		"route {\n "+testBasicAuthBlock+"respond 200\n basic_auth_cooldown 5s\n}\n")
	handler := findRouteHandler(findHandlerRoute(config, cooldownDirective), cooldownDirective)
	if handler["duration"] != json.Number("5000000000") {
		t.Fatalf("expected the local 5s cooldown, got %v", handler)
	}
}

func TestCooldownAdapterRejectsUnclearPairing(t *testing.T) {
	tests := []struct {
		name string
		body string
		err  string
	}{
		{"invalid duration without auth", "basic_auth_cooldown 0s\n", "requires a positive duration"},
		{"multiple auth handlers",
			"route {\n basic_auth_cooldown 3s\n " + testBasicAuthBlock + "vars example between\n " + testBasicAuthBlock + "}\n",
			"cannot pair with multiple basic_auth directives"},
		{"multiple cooldown handlers", "basic_auth_cooldown 3s\n basic_auth_cooldown 5s\n " + testBasicAuthBlock,
			"multiple basic_auth_cooldown directives target the same basic_auth"},
		{"multiple inherited defaults", "basic_auth_cooldown 3s\n basic_auth_cooldown 5s\n handle /private/* {\n " + testBasicAuthBlock + "}\n",
			"multiple basic_auth_cooldown directives target the same basic_auth"},
		{"different marker scope", "basic_auth_cooldown /other* 3s\n" +
			strings.Replace(testBasicAuthBlock, "basic_auth ", "basic_auth /private* ", 1),
			"must be unscoped or match"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, _, err := caddyconfig.GetAdapter("caddyfile-cooldown").Adapt(testSite(test.body), nil)
			if err == nil || !strings.Contains(err.Error(), test.err) {
				t.Fatalf("adaptation error = %v, want message containing %q", err, test.err)
			}
		})
	}
}

func TestPairingPreservesDestinationRouteControls(t *testing.T) {
	authRoute := configObject{
		"group":    "restricted",
		"terminal": true,
		"match":    []any{configObject{"path": []any{"/private*"}}},
		"handle": []any{configObject{
			"handler":   "authentication",
			"providers": configObject{"http_basic": configObject{}},
		}},
	}
	markerRoute := configObject{
		"handle": []any{configObject{"handler": cooldownDirective, "duration": json.Number("3000000000")}},
	}
	rest := configObject{"handle": []any{configObject{"handler": "authentication"}}}
	routes, changed, err := rewriteRoutes([]any{markerRoute, authRoute, rest}, nil)
	if err != nil || !changed || len(routes) != 2 || !reflect.DeepEqual(routes[1], rest) {
		t.Fatalf("rewrite = %v, %v, %v", routes, changed, err)
	}
	wrapped := object(routes[0])
	matchers := []any{configObject{"path": []any{"/private*"}}}
	if wrapped["group"] != "restricted" || wrapped["terminal"] != true || !reflect.DeepEqual(wrapped["match"], matchers) {
		t.Fatalf("route controls changed: %v", wrapped)
	}
}

func testSite(body string) []byte {
	return []byte("http://example.test {\n" + body + "}\n")
}

func adaptTestSite(t *testing.T, body string) configObject {
	t.Helper()
	adapted, _, err := caddyconfig.GetAdapter("caddyfile-cooldown").Adapt(testSite(body), nil)
	if err != nil {
		t.Fatal(err)
	}
	decoder := json.NewDecoder(bytes.NewReader(adapted))
	decoder.UseNumber()
	var config configObject
	if err := decoder.Decode(&config); err != nil {
		t.Fatal(err)
	}
	return config
}

func findHandlerRoute(value any, handler string) configObject {
	switch value := value.(type) {
	case configObject:
		if findRouteHandler(value, handler) != nil {
			return value
		}
		for _, child := range value {
			if found := findHandlerRoute(child, handler); found != nil {
				return found
			}
		}
	case []any:
		for _, child := range value {
			if found := findHandlerRoute(child, handler); found != nil {
				return found
			}
		}
	}
	return nil
}

func findRouteHandler(route configObject, name string) configObject {
	for _, raw := range routeHandlers(route) {
		handler := object(raw)
		if handler["handler"] == name {
			return handler
		}
	}
	return nil
}

func adaptedHandlerOrder(config configObject) []string {
	var order []string
	var visitRoutes func(configObject)
	visitRoutes = func(container configObject) {
		routes, _ := container["routes"].([]any)
		for _, route := range routes {
			for _, raw := range routeHandlers(object(route)) {
				handler := object(raw)
				name, _ := handler["handler"].(string)
				if name == "subroute" {
					visitRoutes(handler)
				} else {
					order = append(order, name)
				}
			}
		}
	}
	servers := object(object(object(config["apps"])["http"])["servers"])
	for _, server := range servers {
		visitRoutes(object(server))
	}
	return order
}

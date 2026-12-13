package basicauthcooldown

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/caddyserver/caddy/v2/caddyconfig"
	_ "github.com/caddyserver/caddy/v2/modules/caddyhttp/rewrite" // Registers handle_path.
)

func TestImportedSiteCooldownIsInheritedByHandlePaths(t *testing.T) {
	const input = `
(default_cooldown) {
	basic_auth_cooldown 3s
}

http://example.test {
	import default_cooldown
	handle_path /qb/* {
		basic_auth {
			qb $2a$04$placeholder
		}
		respond "qb"
	}
	handle_path /files/* {
		basic_auth {
			files $2a$04$placeholder
		}
		respond "files"
	}
	handle /public/* {
		respond "public"
	}
}

http://unrelated.test {
	handle_path /qb/* {
		basic_auth {
			unrelated $2a$04$placeholder
		}
		respond "unrelated"
	}
}
`
	adapted, _, err := caddyconfig.GetAdapter("caddyfile-cooldown").Adapt([]byte(input), nil)
	if err != nil {
		t.Fatal(err)
	}
	decoder := json.NewDecoder(bytes.NewReader(adapted))
	decoder.UseNumber()
	var config configObject
	if err := decoder.Decode(&config); err != nil {
		t.Fatal(err)
	}

	assertAdaptedAuth(t, config, map[string]authPlacement{
		"qb":        {scope: "example.test /qb/*", handler: cooldownDirective, duration: "3000000000"},
		"files":     {scope: "example.test /files/*", handler: cooldownDirective, duration: "3000000000"},
		"unrelated": {scope: "unrelated.test /qb/*", handler: "authentication"},
	})
	if !bytes.Contains(adapted, []byte(`"body":"public"`)) {
		t.Fatalf("public route was removed: %s", adapted)
	}
}

func TestNearestCooldownDefaultIsInheritedInNestedBlocks(t *testing.T) {
	config := adaptTestSite(t, `
	basic_auth_cooldown 3s
	handle /outer/* {
		basic_auth_cooldown 7s
		route /outer/deep* {
			basic_auth {
				nested $2a$04$placeholder
			}
			respond "nested"
		}
	}
	route /other/* {
		handle /other/deep* {
			basic_auth {
				other $2a$04$placeholder
			}
			respond "other"
		}
	}
`)
	assertAdaptedAuth(t, config, map[string]authPlacement{
		"nested": {scope: "example.test /outer/* /outer/deep*", handler: cooldownDirective, duration: "7000000000"},
		"other":  {scope: "example.test /other/* /other/deep*", handler: cooldownDirective, duration: "3000000000"},
	})
}

type authPlacement struct {
	scope    string
	handler  string
	duration json.Number
}

func assertAdaptedAuth(t *testing.T, config configObject, want map[string]authPlacement) {
	t.Helper()
	got := make(map[string]authPlacement)
	var visit func(configObject, string)
	visit = func(container configObject, scope string) {
		routes, _ := container["routes"].([]any)
		for _, rawRoute := range routes {
			route := object(rawRoute)
			routeScope := scope
			matchers, _ := route["match"].([]any)
			for _, matcher := range matchers {
				for _, key := range []string{"host", "path"} {
					values, _ := object(matcher)[key].([]any)
					for _, value := range values {
						text, _ := value.(string)
						routeScope += " " + text
					}
				}
			}
			for _, rawHandler := range routeHandlers(route) {
				handler := object(rawHandler)
				name, _ := handler["handler"].(string)
				if name == "subroute" {
					visit(handler, routeScope)
					continue
				}
				if name != "authentication" && name != cooldownDirective {
					continue
				}
				provider := object(handler["basic_auth"])
				if name == "authentication" {
					provider = object(object(handler["providers"])[basicProvider])
				}
				accounts, _ := provider["accounts"].([]any)
				if len(accounts) != 1 {
					t.Fatalf("expected one account for %s at %s, got %v", name, routeScope, accounts)
				}
				username, _ := object(accounts[0])["username"].(string)
				if _, exists := got[username]; exists {
					t.Fatalf("found duplicate authentication for %q", username)
				}
				duration, _ := handler["duration"].(json.Number)
				got[username] = authPlacement{scope: strings.TrimSpace(routeScope), handler: name, duration: duration}
			}
		}
	}
	servers := object(object(object(config["apps"])["http"])["servers"])
	for _, server := range servers {
		visit(object(server), "")
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("adapted authentication locations and cooldowns = %v, want %v", got, want)
	}
}

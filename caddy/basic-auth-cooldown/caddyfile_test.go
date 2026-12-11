package basicauthcooldown

import (
	"bytes"
	"testing"

	"github.com/caddyserver/caddy/v2/caddyconfig"
)

func TestCaddyfileRequiresOneUnmatchedBasicAuth(t *testing.T) {
	adapter := caddyconfig.GetAdapter("caddyfile")
	if adapter == nil {
		t.Fatal("Caddyfile adapter is unavailable")
	}
	const basicAuth = "basic_auth {\n admin $2a$04$placeholder\n }\n"
	tests := []struct {
		name   string
		nested string
		valid  bool
	}{
		{name: "unmatched Basic Auth", nested: basicAuth, valid: true},
		{name: "missing Basic Auth"},
		{name: "matched Basic Auth", nested: "basic_auth /private {\n admin $2a$04$placeholder\n }\n"},
		{name: "different handler", nested: "respond \"exposed\"\n"},
		{name: "second handler", nested: basicAuth + "respond \"exposed\"\n"},
		{name: "empty Basic Auth", nested: "basic_auth {\n }\n"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			content := []byte("http://example.test {\n basic_auth_cooldown {\n" + test.nested + " }\n}\n")
			config, _, err := adapter.Adapt(content, nil)
			if !test.valid {
				if err == nil {
					t.Fatal("Caddyfile unexpectedly adapted")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Contains(config, []byte(`"handler":"basic_auth_cooldown"`)) {
				t.Fatalf("cooldown handler missing from adapted config: %s", config)
			}
		})
	}
}

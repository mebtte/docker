#!/bin/sh
set -eu

scratch=$(mktemp -d /tmp/basic-auth-cooldown.XXXXXX)
base_url=http://127.0.0.1:20180
custom_url=http://127.0.0.1:20181
stock_url=http://127.0.0.1:20182
public_url=http://127.0.0.1:20183
inherited_url=http://127.0.0.1:20184
password=cooldown-smoke-password
password_hash=$(caddy hash-password --algorithm bcrypt --bcrypt-cost 4 --plaintext "$password")
other_password=cooldown-other-password
other_password_hash=$(caddy hash-password --algorithm bcrypt --bcrypt-cost 4 --plaintext "$other_password")

cat > "$scratch/Caddyfile" <<EOF
{
    admin off
}

(stock_auth) {
    bind 127.0.0.1
    basic_auth {
        smoke $password_hash
    }
    respond "{http.auth.user.id}" 200
}

(common) {
    basic_auth_cooldown 3s
}

$base_url {
    bind 127.0.0.1

    @protected not path /health
    basic_auth_cooldown 3s
    basic_auth @protected {
        smoke $password_hash
    }

    respond /health 200
    respond /upstream-unauthorized "upstream 401" 401
    respond "{http.auth.user.id}" 200
}

$custom_url {
    bind 127.0.0.1

    route {
        basic_auth {
            smoke $password_hash
        }
        respond "{http.auth.user.id}" 200
        # The declaration still applies after a terminal handler.
        basic_auth_cooldown 1s
    }
}

$stock_url {
    import stock_auth
}

$public_url {
    bind 127.0.0.1
    basic_auth_cooldown 3s
    respond "public" 200
}

$inherited_url {
    bind 127.0.0.1
    import common

    handle_path /alpha/* {
        basic_auth {
            alpha $password_hash
        }
        respond "{http.auth.user.id} {path}" 200
    }

    handle_path /beta/* {
        basic_auth {
            beta $other_password_hash
        }
        respond "{http.auth.user.id} {path}" 200
    }
}
EOF

caddy run --config "$scratch/Caddyfile" --adapter caddyfile-cooldown > "$scratch/caddy.log" 2>&1 &
caddy_pid=$!
trap 'kill "$caddy_pid" 2>/dev/null || :; wait "$caddy_pid" 2>/dev/null || :' EXIT

fail() {
    printf '%s\n' "$*" >&2
    cat "$scratch/caddy.log" >&2
    exit 1
}

expect_status() {
    expected=$1
    url=$2
    shift 2
    # Unknown usernames still run Caddy's default-cost bcrypt comparison under QEMU.
    if ! actual=$(curl --silent --show-error --noproxy '*' --connect-timeout 2 --max-time 20 \
        --dump-header "$scratch/headers" --output "$scratch/body" \
        --write-out '%{http_code}' "$@" "$url"); then
        fail "Request to $url failed"
    fi
    [ "$actual" = "$expected" ] || fail "$url: expected HTTP $expected, got $actual"
}

expect_retry_after() {
    grep -Eiq "^Retry-After:[[:space:]]+$1[[:space:]]*\$" "$scratch/headers" ||
        fail "Expected Retry-After matching $1 seconds"
}

expect_challenge() {
    expect_status 401 "$@"
    grep -Eiq '^WWW-Authenticate:[[:space:]]+Basic([[:space:]]|$)' "$scratch/headers" ||
        fail 'Expected a Basic authentication challenge'
}

curl --silent --fail --noproxy '*' --max-time 2 --retry 10 --retry-connrefused --retry-delay 1 \
    "$base_url/health" >/dev/null || fail 'Caddy did not start'

expect_challenge "$base_url/protected"
# A typical page loads multiple authenticated resources at once.
curl --parallel --fail --fail-early --silent --show-error --noproxy '*' --max-time 20 \
    --user "smoke:$password" "$base_url/script[1-10].js" >/dev/null ||
    fail 'Expected all parallel requests with valid credentials to pass'
expect_status 200 "$base_url/protected" --user "smoke:$password"
[ "$(cat "$scratch/body")" = smoke ] || fail 'Authenticated user ID is missing'

expect_status 401 "$base_url/upstream-unauthorized" --user "smoke:$password"
[ "$(cat "$scratch/body")" = 'upstream 401' ] || fail 'Expected downstream 401 response'
expect_status 200 "$base_url/protected" --user "smoke:$password"

expect_challenge "$base_url/protected" --user smoke:wrong
expect_status 429 "$base_url/other" --user "smoke:$password"
expect_retry_after '[1-3]'
expect_status 200 "$base_url/health" --user "smoke:$password"

# Retry partway through and verify the original cooldown still expires on time.
sleep 1.5
expect_status 429 "$base_url/other" --user smoke:wrong
expect_retry_after '[1-3]'
expect_challenge "$base_url/other"
expect_challenge "$base_url/other" --header 'Authorization: Basic !!!'
sleep 1.8
expect_status 200 "$base_url/protected" --user "smoke:$password"

expect_challenge "$base_url/other" --user "unknown:$password"
expect_status 429 "$base_url/protected" --user "smoke:$password"
expect_retry_after '[1-3]'
sleep 3.1
expect_status 200 "$base_url/protected" --user "smoke:$password"

expect_challenge "$custom_url/protected" --user smoke:wrong
expect_status 429 "$custom_url/protected" --user "smoke:$password"
expect_retry_after 1
sleep 1.4
expect_status 200 "$custom_url/protected" --user "smoke:$password"

expect_challenge "$stock_url/protected" --user smoke:wrong
expect_challenge "$stock_url/protected" --user smoke:wrong
expect_status 200 "$stock_url/protected" --user "smoke:$password"

expect_status 200 "$public_url/"
expect_status 200 "$public_url/" --user smoke:wrong
[ "$(cat "$scratch/body")" = public ] || fail 'Expected public response without Basic Auth'

# Both paths inherit the site's duration, with separate cooldowns for their accounts.
expect_status 200 "$inherited_url/alpha/item" --user "alpha:$password"
[ "$(cat "$scratch/body")" = 'alpha /item' ] || fail 'Expected alpha account and stripped path'
expect_challenge "$inherited_url/alpha/other" --user alpha:wrong
expect_status 429 "$inherited_url/alpha/item" --user "alpha:$password"
expect_retry_after '[1-3]'
expect_status 200 "$inherited_url/beta/item" --user "beta:$other_password"
[ "$(cat "$scratch/body")" = 'beta /item' ] || fail 'Expected beta account and stripped path'
expect_challenge "$inherited_url/beta/item" --user beta:wrong
expect_status 429 "$inherited_url/beta/item" --user "beta:$other_password"
expect_retry_after '[1-3]'

printf '%s\n' 'PASS Basic Auth cooldown behavior'

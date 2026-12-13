# Caddy

`mebtte/caddy` extends the official Caddy image with the `basic_auth_cooldown` plugin. A weekly workflow checks for updates and rebuilds the `latest` image as needed.

For more information, see the [GitHub repository](https://github.com/mebtte/docker).

## Usage

Save your configuration as `conf/Caddyfile`. For Docker options, see the [official Caddy image documentation](https://hub.docker.com/_/caddy).

### Caddyfile

Place `basic_auth_cooldown 3s` anywhere in the same block as `basic_auth` or any enclosing block.

```caddyfile
example.com {
	basic_auth_cooldown 3s
	basic_auth {
		admin PASSWORD_HASH
	}
	reverse_proxy localhost:8080
}
```

Invalid credentials trigger a `401` and start a cooldown for that client IP and `basic_auth` block. During the cooldown, Caddy returns `429` with `Retry-After` for any submitted Basic Auth credentials, even valid ones. Requests without credentials still receive `401`.

### Docker

```sh
docker run \
  -d \
  --network host \
  --restart always \
  -v "$PWD/conf:/etc/caddy:ro" \
  -v caddy_data:/data \
  -v caddy_config:/config \
  --name caddy \
  mebtte/caddy
```

### Docker Compose

```yaml
services:
  caddy:
    image: mebtte/caddy
    container_name: caddy
    network_mode: host
    restart: always
    volumes:
      - ./conf:/etc/caddy:ro
      - caddy_data:/data
      - caddy_config:/config

volumes:
  caddy_data:
  caddy_config:
```

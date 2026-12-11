# Caddy

`mebtte/caddy` extends the official Caddy image with the `basic_auth_cooldown` plugin. A weekly workflow checks for updates and rebuilds the `latest` image as needed.

For more information, see the [GitHub repository](https://github.com/mebtte/docker).

## Usage

Save your configuration as `conf/Caddyfile`. For Docker options, see the [official Caddy image documentation](https://hub.docker.com/_/caddy).

### Caddyfile

Set `basic_auth_cooldown` to a positive duration in the same site or `route` block as `basic_auth`. The declarations can appear in either order with other directives between them. The cooldown applies at the original position of `basic_auth` and is ignored in a block without Basic Auth.

```caddyfile
example.com {
    basic_auth_cooldown 3s
    basic_auth {
        admin PASSWORD_HASH
    }
    # ...
}
```

Invalid credentials start a cooldown for the client IP. During the cooldown, requests with Basic Auth credentials receive `429` with `Retry-After`. Use `--adapter caddyfile-cooldown` to reload, adapt, or validate this Caddyfile manually.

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

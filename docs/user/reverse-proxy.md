# Reverse proxy

Thicket serves plain HTTP on port 80 of the `thicket-web` container, published
on host port `8080`. The default Compose file binds that to every interface, so
on a reachable host it is exposed without TLS — and until the setup wizard runs,
without any authentication at all. Put a TLS-terminating proxy in front of it for
anything beyond local use; if only this machine should reach the stack, bind loopback
with `ports: ["127.0.0.1:8080:80"]`. The proxy must forward the real client
protocol and address, and Thicket must be told to trust it — otherwise client IPs
collapse onto the proxy and the per-IP rate limits stop protecting you.

Two knobs matter:

- `THICKET_WEB_TRUSTED_PROXIES` (thicket-web / Caddy): space-separated CIDRs
  whose `X-Forwarded-Proto` / `X-Forwarded-For` are kept instead of
  overwritten. Default: loopback only.
- `THICKET_TRUSTED_PROXIES` (thicket-api): comma-separated CIDRs whose
  `X-Forwarded-*` the API trusts, for the session cookie's `Secure` flag and
  share links. The default (private ranges) covers a proxy on the same host
  or on the compose network.

Also set `THICKET_BASE_URL` to the public URL (for example
`https://notes.example.com`) so published-page and invite links are always
correct. Add these under each service's `environment:` block in your
`docker-compose.yml`, then `docker compose up -d`.

## Caddy

Caddy is already inside `thicket-web`; if your front door is another Caddy:

```caddy
notes.example.com {
    reverse_proxy 127.0.0.1:8080
}
```

The front Caddy connects from loopback, which the default
`THICKET_WEB_TRUSTED_PROXIES` already trusts. If it runs in another container
or on another host, set `THICKET_WEB_TRUSTED_PROXIES` to that peer's address
(or CIDR) before `docker compose up -d`.

## Traefik

Label the `thicket-web` service and let Traefik reach it on the shared
network:

```yaml
services:
  thicket-web:
    # ... existing config ...
    labels:
      - traefik.enable=true
      - traefik.http.routers.thicket.rule=Host(`notes.example.com`)
      - traefik.http.routers.thicket.entrypoints=websecure
      - traefik.http.services.thicket.loadbalancer.server.port=80
```

Traefik connects over the Docker network, so add its network (or container
IP range) to `THICKET_WEB_TRUSTED_PROXIES` and `THICKET_TRUSTED_PROXIES`.

## Nginx Proxy Manager

1. Add a proxy host: domain `notes.example.com`, scheme `http`, forward
   hostname `127.0.0.1` (or the compose host), port `8080`.
2. Enable "Websocket support" and "Block common exploits".
3. Request a Let's Encrypt certificate; force HTTPS.

NPM connects from the Docker bridge or the host. If it runs in a container on
the same compose network, set `THICKET_WEB_TRUSTED_PROXIES` and
`THICKET_TRUSTED_PROXIES` to its address; from the host network the default
loopback/private-range values usually suffice. Test afterwards: sign in, then
check **System → Logs** — client IPs should be your real addresses, not the
proxy's.

## Checking it works

- Sign in over HTTPS; the session cookie must carry the `Secure` flag
  (browser dev tools → Application → Cookies).
- Publish a page and copy its share link: it must use your public HTTPS URL.
- Watch **System → Logs** while browsing: forwarded client IPs, not `127.0.0.1`
  or the proxy container, unless the proxy truly is on the same host.

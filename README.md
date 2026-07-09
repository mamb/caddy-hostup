[HostUp](https://hostup.se) module for Caddy
============================================

This package contains a DNS provider module for [Caddy](https://github.com/caddyserver/caddy). It
can be used to manage DNS records with [HostUp](https://hostup.se).

## Caddy module name

```
dns.providers.hostup
```

## Building

Not on the Caddy download page, so build with [xcaddy](https://github.com/caddyserver/xcaddy):

```
xcaddy build --with github.com/mamb/caddy-hostup
```

## Authenticating

Create an API key at <https://cloud.hostup.se/api-management> with the
`read:dns`, `write:dns` and `read:domains` scopes.

## Config examples

To use this module for the ACME DNS challenge, [configure the ACME issuer in your Caddy JSON](https://caddyserver.com/docs/json/apps/tls/automation/policies/issuer/acme/) like so:

```json
{
	"module": "acme",
	"challenges": {
		"dns": {
			"provider": {
				"name": "hostup",
				"api_token": "YOUR_API_KEY"
			}
		}
	}
}
```

or with the Caddyfile:

```
# globally
{
	acme_dns hostup {
		api_token "YOUR_API_KEY"
	}
}
```

```
# one site
tls {
	dns hostup {
		api_token "YOUR_API_KEY"
	}
}
```

The token may also be given as a single argument (`hostup {env.HOSTUP_API_KEY}`),
which is handy for reading it from an environment variable.

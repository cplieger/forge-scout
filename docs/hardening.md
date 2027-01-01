# Security

This page covers what forge-scout exposes, how it keeps your tokens, the hardened compose settings and what the image contains. It is for operators who want to lock a deployment down further than the quick start.

## What it exposes

| Port | What answers | Who may call |
| --- | --- | --- |
| `29240` | The app and its API, over HTTPS | Everybody who signs in, and API keys with the rights you gave them |
| `29241` | Health and metrics, over plain HTTP | Everybody who reaches the port, so keep it on your network |
| `29242` | A redirect to HTTPS | Everybody |

The quick start publishes `29240` alone. Every port answers only to an IP address, to `localhost` and to the names you gave it, which stops a web page elsewhere from reaching forge-scout through your browser. The names for `29240` and `29242` are in the settings under **Sign-in**, and those for `29241` under **Proxies, certificate and monitoring**. Only an owner who has just signed in can change them.

Everybody needs a second factor to sign in, an authenticator app or a passkey, until an owner switches that off in the settings. forge-scout has passkeys once it has a name of its own with `https`, since a passkey belongs to a name.

forge-scout sends requests to the sites you connect and to nothing else. It reads your sites by itself. It changes something there only when you, or an API key with that right, asked for it. A connection refuses an address of your home network until you allow that for the connection, and takes an `http://` address only there.

## Behind a reverse proxy

1. Let the proxy call `https://<address of the machine>:29240`, trust `data/tls-public/bundle.pem` and expect the name `forge-scout.internal` in the certificate. If it is in the same Docker network, it can call port `29242` over plain HTTP. It has to send `X-Forwarded-For`, set `X-Forwarded-Proto` itself, and pass on the `Host` header as it came.
2. Open forge-scout by its IP address. In the settings, add the name people use under **Sign-in**, and the address of the proxy under **Proxies, certificate and monitoring**.

Caddy from version 2.11 on puts another name into `Host` when it calls an `https` address, so tell it not to:

```caddyfile
scout.example.com {
	reverse_proxy https://192.168.1.10:29240 {
		header_up Host {hostport}
		transport http {
			tls_trust_pool file /etc/caddy/forge-scout.pem
			tls_server_name forge-scout.internal
		}
	}
}
```

`forge-scout.pem` is a copy of `data/tls-public/bundle.pem`, and `192.168.1.10` is the machine forge-scout runs on.

Without the second step forge-scout takes every visitor for the proxy, so one person who types a wrong password too often slows everybody down. A proxy in Docker often has no fixed address. You can enter the network it shares with forge-scout then, such as `172.20.0.0/16`. Every container in that network can claim to be any visitor, so keep others out of it.

## A certificate that browsers trust

forge-scout makes its own certificate. If certbot, acme.sh or another program renews one for your name, mount its folder and enter the two paths under **Proxies, certificate and monitoring**:

```yaml
    volumes:
      - "./data:/data"
      - "/etc/letsencrypt:/etc/letsencrypt:ro"
```

For certbot these are `/etc/letsencrypt/live/<name>/fullchain.pem` and `privkey.pem`. Mount the whole folder, since the files in `live` are links into another one. The user forge-scout runs as has to be able to read both. A renewed certificate is used within a minute, without a restart. The bare IP address keeps forge-scout's own certificate, so that way in works whatever happens to a renewal.

## How it keeps your tokens

- Every token is encrypted in the data folder with the key in `KEY_PATH`. Keep a copy of that file in another place. Without it, every site has to be connected again.
- If the key file is missing and stored secrets need it, or if it is that of another installation, forge-scout makes no new one. It is unhealthy, says which file it needs and leaves your sites alone until you put the file back and start it again, so a disk that was mounted late costs nothing.
- If you have made a new key with `admin new-key` and the old key file turns up later, keep the new one in its place. The old one opens only what was stored before, and nothing you have entered since.
- No page, API answer, log line or backup shows a token. For a leaked secret that a site reports, forge-scout keeps the place and the kind, never the secret itself.
- No [backup](backups.md) holds a password or an API key. What you delete in forge-scout, such as a person or a connection, stays in the backups made before, until the last of them is removed.
- If you put `KEY_PATH` on another disk than the data folder, somebody who copies the data folder cannot open the tokens.

## Hardened deployment

[Pin the image by digest](https://github.com/cplieger/docs/blob/main/docs/images.md#pinning-a-digest) and add these lines to the quick start service. [Hardening a compose file](https://github.com/cplieger/docs/blob/main/docs/hardening.md) explains each setting.

```yaml
    read_only: true
    cap_drop:
      - ALL
    security_opt:
      - no-new-privileges:true
```

forge-scout writes to `./data` alone, so it needs no tmpfs with `read_only: true`.

## What the image contains

The image is built on distroless static and runs as the `nonroot` user, uid 65532, with no shell and no package manager. The example compose runs it as `PUID` and `PGID` instead, so your host user owns the files in `./data`. The image holds one static Go binary, an empty `/data` folder and the license text of every bundled component under `/usr/share/licenses/`.

| Dependency | Source |
| --- | --- |
| golang | [Go](https://hub.docker.com/_/golang), the build stage only |
| Distroless static | [Distroless](https://github.com/GoogleContainerTools/distroless) |
| cplieger/forgeapi | [forgeapi](https://github.com/cplieger/forgeapi), the client for every site |
| cplieger/access | [access](https://github.com/cplieger/access), the accounts, the sign-in and the API keys |
| cplieger/go | [The base libraries](https://github.com/cplieger/go), such as the HTTP server, the store and the checks on outgoing requests |
| modernc.org/sqlite | [SQLite in Go](https://gitlab.com/cznic/sqlite), the database |

[Renovate](https://github.com/renovatebot/renovate) updates every dependency, and each is pinned by digest or version, so a build can be reproduced.

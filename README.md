# forge-scout

[![Image Size](https://img.shields.io/endpoint?url=https://raw.githubusercontent.com/cplieger/forge-scout/badges/size.json)](https://github.com/cplieger/forge-scout/pkgs/container/forge-scout) [![Platforms](https://img.shields.io/badge/platforms-amd64%20%7C%20arm64-blue)](https://github.com/cplieger/forge-scout/pkgs/container/forge-scout) [![base: Distroless](https://img.shields.io/badge/base-Distroless_nonroot-4285F4?logo=google)](https://github.com/cplieger/forge-scout/blob/main/Dockerfile) [![Mutation](https://img.shields.io/endpoint?url=https://raw.githubusercontent.com/cplieger/forge-scout/badges/mutation.json)](https://github.com/cplieger/forge-scout/issues?q=label%3Agremlins-tracker) [![SBOM](https://img.shields.io/badge/SBOM-SPDX-1D4ED8)](https://github.com/cplieger/forge-scout/releases)

<!-- hub-overview BEGIN -->
forge-scout is a web app that shows what waits for you on GitHub, GitLab, Gitea and Forgejo: pull requests to review or merge, issues that need an answer, failing workflows and security alerts. You can act on them there too.

forge-scout is free software under the GPL-3.0-or-later license.

## What it does

One page shows what needs you across all your repositories, and what you can leave alone.

- Sorts what waits: first what is broken, then what you have to decide, then what has gone quiet.
- Merges, closes, reopens and labels, one item or many at once.
- Runs failed workflows again, and turns workflows on that a site switched off.
- Shows merge queues, and how busy your runners were over time.
- Lists open alerts for code, dependencies and secrets on GitHub.
- Lets several people use it, each with their own accounts.

## Who it is for

It is for people who look after more repositories than they can open every day, on one site or on several. It reads the sites by itself every few minutes and needs no webhooks, so it can run at home without being reachable from outside. You need Docker and an account on at least one of the four.
<!-- hub-overview END -->

## Quick start

forge-scout 4 is still being built on this branch. Everything above works through its [API](docs/api-reference.md), and the web pages are not here yet: until they are, steps 4 and 5 are calls. `POST /api/auth/setup/password` takes `username`, `password` and, where it asks for one, the setup token as `token`. It answers a `ticket`. Send that to `POST /api/auth/pending/totp/begin` for the secret of your authenticator app, and with the first `code` to `POST /api/auth/pending/totp/finish`, which signs you in. Then call `forge.test` and `forge.connect`. forge-scout starts empty and reads no configuration file, token variable or run state of forge-scout 3.

1. Save this as `compose.yaml` in a folder of its own:

   ```yaml
   services:
     forge-scout:
       image: ghcr.io/cplieger/forge-scout:v4
       container_name: forge-scout
       restart: unless-stopped
       # Must own the ./data host folder. If .env sets PUID and PGID, those numbers are used.
       user: "${PUID:-1000}:${PGID:-1000}"

       ports:
         # Open https://<this machine's address>:29240. The certificate is forge-scout's own,
         # so your browser asks once whether to trust it.
         - "29240:29240"

       volumes:
         # Accounts, connected sites and what was read. Run "mkdir -p data && sudo chown 1000:1000 data"
         # before the first start. If .env sets PUID and PGID, use those numbers.
         - "./data:/data"
   ```

2. In that folder, run `mkdir -p data && sudo chown 1000:1000 data`.
3. Run `docker compose up -d` and open `https://<address of the machine>:29240`. The certificate is forge-scout's own, so your browser asks once whether to trust it.
4. Create the first account, which looks after forge-scout, with a password and an authenticator app. If the page asks for a setup token, `docker exec forge-scout /forge-scout admin setup-token` prints it. It asks when you open it from outside your network, or when backups or a proxy are there.
5. Connect a site. [Connecting your accounts](docs/connecting.md) says what each of them needs.
6. To open forge-scout by a name, such as `https://scout.example.com:29240`, add it in the settings under **Sign-in**, with its port. Then open it by that name and make it the address. Passkeys work from then on, on each device that trusts `data/tls-public/bundle.pem`.

What waits for you is there after the first seconds. The first reading of 100 repositories with all their workflow runs takes up to ten minutes.

## Ports

| Port | Description |
| --- | --- |
| `29240` | The app and its API over HTTPS |
| `29241` | `/healthz`, `/readyz` and `/metrics`, without a sign-in. The example does not publish it |
| `29242` | Plain HTTP, which sends browsers on to HTTPS. The example does not publish it |

## Configuration reference

You set everything else in the app itself. An empty variable counts as unset.

| Variable | Description | Default |
| --- | --- | --- |
| `LISTEN_ADDR` | Address of the HTTPS port, `host:port` or `:port` | `:29240` |
| `OPS_LISTEN_ADDR` | Address of the port for health and metrics | `:29241` |
| `PLAIN_LISTEN_ADDR` | Address of the plain HTTP port | `:29242` |
| `DATA_DIR` | Folder for everything forge-scout keeps. It must exist, on a disk of the machine and not on NFS or SMB | `/data` |
| `KEY_PATH` | File with the key that encrypts the tokens | `keys/forge-scout.key` in `DATA_DIR` |
| `ADMIN_SOCKET` | Socket for the `admin` commands, in a folder of its own | `admin/admin.sock` in `DATA_DIR` |
| `TZ` | Time zone of the nightly backup and of the days in the statistics, such as `Europe/Paris`, until you choose one in the settings | UTC |
| `LOG_FORMAT` | Form of the log on standard output, `json` or `text` | `json` |

## Security

- **Publish only port `29240`** outside your network. The port for health and metrics has no sign-in.
- Everybody signs in with a password and an authenticator app, or with a passkey. If an owner switches the second factor off, a password alone is enough, and forge-scout belongs into your home network then. Each account and each API key has only the permissions you give it.
- Tokens of your sites are encrypted in the data folder with the key in `KEY_PATH`. No page, answer or log line shows one, and no backup holds one: after you bring a backup back on a new server, connect each site again.
- A person's own account shows what it can read to that person alone, except for the owners they name for everybody. It never acts for anybody else.
- The image has no shell, runs without root and works with a read-only root filesystem.

[Security](docs/hardening.md) lists what each port answers, says how to put forge-scout behind a reverse proxy or give it a certificate that browsers trust, and has the hardened compose settings.

## Troubleshooting

- The container stops at once. `docker logs forge-scout` names the variable or the folder that is wrong. The usual cause is a `data` folder that belongs to another user than the container runs as.
- The page answers `403` with `host_not_allowed`. Open forge-scout by its IP address, which says what is wrong if the accounts do not open, and add the name in the settings under **Sign-in**. If only the name reaches it, run `docker exec forge-scout /forge-scout admin set-address https://scout.example.com:29240` with your own name, and with the port you open it by. Behind a reverse proxy, add `--proxy` and the address of the proxy.
- Nobody can open forge-scout any more since a proxy, a certificate or a name for monitoring was changed. `docker exec forge-scout /forge-scout admin reset-reach` forgets all three. Then open it by its IP address at the HTTPS port.
- The container is unhealthy. `docker exec forge-scout /forge-scout health` says why.
- The key file is missing. Stop forge-scout, put the file back or mount the disk it is on, and start it again. It makes no new key while stored tokens need the old one.
- The key file is not the right one or cannot be used. `docker exec forge-scout /forge-scout health` names the condition, such as `key_file_foreign` for that of another installation. [Monitoring](docs/monitoring.md#conditions) has the steps for each.
- The key file is lost for good. If `health` names `key_file_older`, leave the file where it is, because it still opens what was stored before. If another wrong or a damaged one lies in its place, stop forge-scout, move that one away and start it again. Then run `docker exec forge-scout /forge-scout admin new-key` and restart the container. People, connections and settings stay. Give each site its token again. Whoever has an authenticator app signs in with a passkey or the recovery code and sets up a new app. Whoever has neither needs `docker exec forge-scout /forge-scout admin temporary-password NAME --reset-second-factor --keep-keys`, which prints a password for one sign-in and ends their passkeys. Without `--keep-keys` their API keys end too.
- Nobody can sign in. `docker exec forge-scout /forge-scout admin help` lists the commands that help.
- The data does not open. `docker compose run --rm forge-scout store help` lists the commands that check it and bring a backup back.

## Monitoring

forge-scout says what is wrong with itself in the app, at `GET /api/status`, in its log and as metrics for Prometheus. Alert rules for Prometheus and for Loki are in [`alerts/`](alerts/). [Monitoring and alerts](docs/monitoring.md) lists every condition with what to do.

## Documentation

- [Connecting your accounts](docs/connecting.md) is for whoever connects a site: the GitHub App, tokens and their permissions.
- [Monitoring and alerts](docs/monitoring.md) is for whoever runs the server.
- [Backups](docs/backups.md) says what is backed up, how to keep it on another disk and how to bring it back.
- [Using the API](docs/api.md) is for whoever writes a script or an agent. The [API reference](docs/api-reference.md) has every call, with the same content as [OpenAPI](docs/openapi.json).
- [Upgrading from version 3](docs/upgrading-to-v4.md) is for whoever ran forge-scout 3.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md).

## Disclaimer

This project is built with care and follows security best practices, but it is intended for personal / self-hosted use. No guarantees of fitness for production environments. Use at your own risk.

This project was built with AI assistance. The human maintainer defines architecture, supervises implementation, and makes all final decisions.

## License

GPL-3.0-or-later. See [LICENSE](LICENSE). The image carries the license text of every bundled component under `/usr/share/licenses/`.

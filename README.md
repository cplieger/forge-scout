# forge-scout

[![Image Size](https://img.shields.io/endpoint?url=https://raw.githubusercontent.com/cplieger/forge-scout/badges/size.json)](https://github.com/cplieger/forge-scout/pkgs/container/forge-scout) [![Platforms](https://img.shields.io/badge/platforms-amd64%20%7C%20arm64-blue)](https://github.com/cplieger/forge-scout/pkgs/container/forge-scout) [![base: Distroless](https://img.shields.io/badge/base-Distroless_nonroot-4285F4?logo=google)](https://github.com/cplieger/forge-scout/blob/main/Dockerfile) [![Mutation](https://img.shields.io/endpoint?url=https://raw.githubusercontent.com/cplieger/forge-scout/badges/mutation.json)](https://github.com/cplieger/forge-scout/issues?q=label%3Agremlins-tracker) [![SBOM](https://img.shields.io/badge/SBOM-SPDX-1D4ED8)](https://github.com/cplieger/forge-scout/releases)

<!-- hub-overview BEGIN -->
forge-scout is a web UI over the open pull requests, open issues and failing CI workflows that wait on you across your repositories on GitHub, GitLab, Gitea and Forgejo, with code-scanning alerts on GitHub.

forge-scout is free software under the GPL-3.0-or-later license.
<!-- hub-overview END -->

## Status

forge-scout 4 is being rebuilt as a web app, and this branch does not read any forge yet. It reads no config file, token variable or run state file of forge-scout 3, and it ships no Grafana dashboard. The quick start, configuration and documentation pages return as the features they describe land.

## Ports and environment

forge-scout listens on two ports:

| Port | Setting | Serves |
| --- | --- | --- |
| `29242` | `PLAIN_LISTEN_ADDR` | the web page and its API over plain HTTP; until they land, every path answers `404` with the code `not_found` |
| `29241` | `OPS_LISTEN_ADDR` | `GET /healthz`, `GET /readyz` and `GET /metrics` only, for the container healthcheck, a readiness probe and a Prometheus scraper |

Both ports answer only a request whose `Host` is an IP address, `localhost` or a name in `ALLOWED_HOSTS`, or one sent from inside the container over loopback; any other host gets `403` with the code `host_not_allowed`. Neither port asks for a sign-in yet, so publish them only to a network you trust.

| Variable | Default | Format |
| --- | --- | --- |
| `PLAIN_LISTEN_ADDR` | `:29242` | a listen address, `host:port` or `:port`; spaces at either end are ignored |
| `OPS_LISTEN_ADDR` | `:29241` | the same; it may not bind the socket `PLAIN_LISTEN_ADDR` binds, and the start fails naming both if it would |
| `DATA_DIR` | `/data` | an absolute path to an existing directory, which holds `forge-scout.db` |
| `ADMIN_SOCKET` | `/run/forge-scout/admin.sock` | an absolute path to the admin socket, in a directory of its own owned by the user forge-scout runs as with mode `0700`; the start fails naming `ADMIN_SOCKET` if that directory is open to group or other |
| `ALLOWED_HOSTS` | empty | host names separated by commas, such as `forge-scout,scout.example.com`; an entry that is not a host name is left out, and one warning line names its position in the list, counting from 1 |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error`; any other value logs at `info` with a warning |

An empty variable is the same as an unset one. forge-scout logs JSON lines to standard output.

`forge-scout health` asks `/healthz` on the ops port over loopback and exits 0 when it answers `200`, which the image's `HEALTHCHECK` runs. `/healthz` answers `503` while forge-scout starts or stops, and when `forge-scout.db` cannot be opened; its `reasons` say which, and `/readyz` answers the same checks. A data file that cannot be opened does not stop the start: both ports serve, and `/healthz` names the file and why (`damaged`, `format`, `newer`, `unreadable` or `unwritable`). A data file another forge-scout process holds does: the start waits 5 seconds for it, then exits 1 naming the file.

`forge-scout version` prints the version and `forge-scout help` lists the commands, with `forge-scout help <command>` giving one command's arguments and exit codes; neither reads a variable or needs a running server.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md).

## Disclaimer

This project is built with care and follows security best practices, but it is intended for personal / self-hosted use. No guarantees of fitness for production environments. Use at your own risk.

This project was built with AI assistance. The human maintainer defines architecture, supervises implementation, and makes all final decisions.

## License

GPL-3.0-or-later. See [LICENSE](LICENSE). The image carries the license text of every bundled component under `/usr/share/licenses/`.

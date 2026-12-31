# Upgrading from version 3

This page covers how you move from forge-scout 3 to forge-scout 4, and where each setting of the old configuration file is now. Read it before you change the image to version 4.

forge-scout 3 read a file and wrote log lines for a Grafana dashboard. forge-scout 4 is an app of its own. You set it up in the app, it shows what waits, and you act there.

It takes nothing over from version 3. The old file holds only your settings, and forge-scout reads the runs again from your sites.

## Move over

1. Keep the folder of version 3 as it is, with `config.yaml`, its `data` folder and `.env`. Run `docker compose down` in it.
2. Make a new folder for version 4 with the `compose.yaml` of the [quick start](../README.md#quick-start). It has a port, a data folder and `ALLOWED_HOSTS`, and no token and no configuration file.
3. Create the `data` folder in there, empty, on a disk of this machine. forge-scout refuses to start with its data on a network share such as NFS or SMB, because a database is damaged there.
4. Start it, create the first account and connect each site, with the steps in [Connecting your accounts](connecting.md). A token that can only read shows everything and changes nothing. To act from forge-scout, sign in with an App of your own or give the token more permissions.
5. Enter your rules and settings with the table below.
6. Delete the old folder when you are sure that you do not want to go back. The statistics of version 4 begin with the runs of the last eight days that your sites still list, so the older counts are in the old folder and in your logs alone.

Both versions can run beside each other for a while, if you give one of them another container name. They then share the hourly allowance of your account.

## Where each setting is now

| Version 3 | Version 4 |
| --- | --- |
| `connections` with `name`, `url`, `api_url`, `token`, `owners` | The connections, one for each account |
| `private_addresses`, `allow_plaintext` | One switch of the connection, for an address of your home network. It allows `http://` too, but only for a private IP address or a home name such as `git` or `git.lan`. A site on the internet needs `https://` |
| `scan_interval` | **Reading**, the time between two rounds. It begins with 2 minutes, because most rounds ask only what changed |
| `lookback` | Not needed. forge-scout keeps the runs that matter and catches up on the days it did not run |
| `log_level` | **Log** |
| `exclude`, for all connections or for one | **Left out**, with a rule for each. A rule can name a site |
| `exclude_repos` | **Left out**, a rule with the repository alone |
| `bot_authors` | **Reading**, the accounts that count as robots |
| `security.enabled: false`, `security.skip_repos` | **Left out**, a rule on findings, for a site, an owner or a repository |
| `security.skip_forks` | **Reading**, the findings of forks. They are left out from the start, as before |
| `security.include_private` | **Reading**, the findings of private repositories. They are read from the start, where the site has them |
| `CONFIG_PATH`, `GITHUB_TOKEN` and the other variables | None. The [configuration reference](../README.md#configuration-reference) lists what is left |

A title in a rule is still a regular expression. It no longer tells capital letters from small ones, unless it begins with `(?-i)`.

## What took the place of the dashboard

| Version 3 | Version 4 |
| --- | --- |
| The log lines `ci run`, `open pull request`, `scan complete` and the others, and the Grafana dashboard that read them | The app and its [API](api-reference.md). The lines are gone, so the old dashboard gets no new data |
| The scan's figures in the log | [`/metrics`](monitoring.md#metrics) |
| Two alert rules for Loki | [Alert rules](monitoring.md) for Prometheus, and the same for Loki |
| `forge-scout trigger` from a scheduler | The call `connections.refresh` with an API key. forge-scout reads by itself, so most setups need neither |
| Standard output | Standard error, still as JSON. Set `LOG_FORMAT` to `text` if you would rather read it that way |

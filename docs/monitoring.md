# Monitoring and alerts

forge-scout serves a metrics page and ships alert rules for Prometheus. The rules tell you when forge-scout itself cannot do its work, such as a token that a site no longer takes. What waits for you on your sites is not an alert: forge-scout shows it.

## What you get

| You run | You get | You set up |
| --- | --- | --- |
| Prometheus, Mimir or VictoriaMetrics, with Alertmanager | Alerts, `up` and the series below | A scrape of the ops port as job `forge-scout`, and `alerts/promql.yaml` |
| Loki and Alertmanager, without a metric store | The same alerts, from the log | The container's logs in Loki, the log level at `info`, and `alerts/logql.yaml` |
| Grafana-managed alerting only | The same rules, imported into Grafana | A Prometheus data source and the rules |
| Docker or Unraid only | The status in forge-scout, and Docker health | An uptime prober on `/healthz`, or something that watches Docker health |

## Metrics

The page is at `http://<host>:29241/metrics`. `OPS_LISTEN_ADDR` sets the address. The page has no login, so keep the port on your network. The scraper must use the IP address of the host, or a name that an owner has entered in the settings under **Proxies, certificate and monitoring**. For a Prometheus in the same Docker network that is the name of the container, `forge-scout`.

No label names a repository, a person or a token. The label `connection` and, for some codes, `id` hold the name you gave a connection when you connected the site.

| Series | Type | Labels | Meaning |
| --- | --- | --- | --- |
| `forge_scout_condition` | gauge | `code`, `id` | 1 while something is wrong, 0 otherwise. [Conditions](#conditions) lists the codes |
| `forge_scout_reading_last_success_timestamp_seconds` | gauge | `connection` | When something was read last through this connection, 0 before the first time |
| `forge_scout_reading_deadline_timestamp_seconds` | gauge | `connection` | By when the reading under way, or the next one, has ended, 0 where none comes by itself |
| `forge_scout_reading_last_duration_seconds` | gauge | `connection` | How long the last reading of everything took, 0 before the first. forge-scout reads everything every 15 minutes, and in between only what changed. A rising line points to a slow site or to more repositories |
| `forge_scout_site_requests_total` | counter | `connection`, `pool`, `operation` | What forge-scout's own requests took of what the site allows your account, in the site's unit: requests, or points for a query. `operation` says what was read. What you press is not in it |
| `forge_scout_site_allowance_remaining` | gauge | `connection`, `pool` | What the site said last is left for the account, for every program that uses it. A site that does not say has no series |
| `forge_scout_site_allowance_limit` | gauge | `connection`, `pool` | What the site allows in all, 0 where it does not say |
| `forge_scout_site_cached_reads_total` | counter | `connection`, `answer` | Reads for which forge-scout can keep the answer: `unchanged` where the kept one was still right, `full` where the site sent a new one |
| `forge_scout_site_requests_saved_total` | counter | `connection` | Unchanged answers that the site did not count, as GitHub does |
| `forge_scout_http_requests_total` | counter | `method`, `route`, `code`, `refusal` | Requests to the app, with why one was refused before it reached a call |
| `forge_scout_http_request_duration_seconds` | histogram | none | How long they took |
| `forge_scout_store_file_bytes` | gauge | `file` | The size of a file of the store with its log |
| `forge_scout_store_unused_bytes` | gauge | `file` | The room of deleted rows inside the file, which new rows use again |
| `forge_scout_store_max_bytes` | gauge | `file` | The limit of the file from the settings. A file without one has no series |
| `forge_scout_store_log_bytes` | gauge | `file` | The size of the log beside the file |
| `forge_scout_store_disk_free_bytes` | gauge | none | The room left on the disk of the store |
| `forge_scout_store_saves_total` | counter | `file`, `result` | Saves by how they ended: `saved`, `failed` for one that SQLite or the disk refused, `refused` for one that forge-scout or a rule of the store refused |
| `forge_scout_backup_last_success_timestamp_seconds` | gauge | `file` | When the last good backup was made, 0 before any |
| `forge_scout_backup_failures_total` | counter | `file` | Tries to make a backup that failed |
| `forge_scout_backup_deadline_timestamp_seconds` | gauge | none | By when the next nightly backup has to have ended, 0 while there are none |
| `forge_scout_backup_enabled` | gauge | none | 1 while nightly backups are on |
| `forge_scout_errors_logged_total` | counter | `event` | Lines that forge-scout logged at ERROR, by the [name of the line](#log-lines) |
| `forge_scout_build_info` | gauge | `version` | 1, with the running version |

The page also carries the Go runtime and process families (`go_*`, `process_*`) under the names of Go's official Prometheus client, so stock Go dashboards work.

## Conditions

`GET /api/status` lists what is wrong now, and the metric `forge_scout_condition` reads the same list. `GET /api/status/codes/all` describes every code to a program.

| Code | What it means | What to do |
| --- | --- | --- |
| `connection_refused` | A site does not take the token of a connection any more. Nothing is read or done there. forge-scout tries again after 5 and after 30 minutes, and then no more, also after a restart | Connect the site again with a new token, or have it read again (`connections.refresh`) if the site was wrong |
| `connection_token_lost` | The stored token does not open, because the key file is another one | Put the old key file back, or connect the site again |
| `connection_unread` | Nothing can be read at a site, so what you see of it is old | Check that the site answers. If the reason is `store_unavailable`, the site is not why: read the log. forge-scout tries again by itself |
| `connection_allowance_used` | forge-scout used half of what the site allows your account in an hour | Nothing. Reading goes on when the hour is over, and what you press still goes through |
| `connection_stalled` | A reading of a connection does not end, so what you see of it is old. forge-scout hangs | Restart forge-scout. The log shows what came last |
| `connection_partial` | Some lists of a site did not come whole at the last try, so something can be missing. What the site does not offer at all is not counted | Read the log for the list and the reason. forge-scout tries again by itself |
| `connection_without_encryption` | An address of a site begins with `http://`, so the token is sent in the clear | Give the site a certificate and connect it by `https://` |
| `connection_without_person` | An account at a site belonged to a person who is not in forge-scout any more. It goes on reading for everybody and acts for nobody | Take it as yours, give it to everybody or remove it, in the connections |
| `key_file_foreign` | The key file is that of another installation, so no stored secret opens. Nothing is read or changed at your sites, and nobody can sign in with an authenticator app | Stop forge-scout, put the right file in its place, and start it again. If yours is lost for good, move the wrong one away and start forge-scout, then go on as with `key_file_missing` |
| `key_file_gone` | The key file went away while forge-scout runs, or one with another key lies in its place. forge-scout still has the key, so nothing is lost yet | **Do not stop or restart forge-scout.** Switch off what updates or restarts it by itself. Put the right file back, readable for the user that forge-scout runs as, or mount the disk it is on. Without the file the next start loses every token and every authenticator app. If there is no copy anywhere, first have a new token ready for each site, and see that each person has a passkey or their recovery code. Then restart forge-scout and go on as with `key_file_missing`. Until the file is back no backup is removed, and none can be brought back |
| `key_file_missing` | The key file is missing although stored secrets need it. The app shows what it has stored, but it reads and changes nothing at your sites, and nobody can sign in with an authenticator app | Stop forge-scout, put the file back, or mount the disk it is on, and start it again. forge-scout makes no new key by itself, because that would cost every token. If the file is lost for good, run `docker exec forge-scout /forge-scout admin new-key` and restart the container |
| `key_file_older` | The key file is one from before. What was stored since the day in `later_key_at` does not open with it, so forge-scout uses none of it | Stop forge-scout, put the later file in its place, and start it again. If that one is lost for good, run `docker exec forge-scout /forge-scout admin new-key`, restart the container, and enter again what you have entered since that day |
| `key_file_unusable` | The key file is there and cannot be used. `reason` says why: `damaged` for an empty file or one without a key, `wrong_owner` for a file of another user, such as a copy made by root, `no_access` for one that forge-scout may not read, or `other` | Stop forge-scout. For `damaged` put a good copy in its place. For `wrong_owner` and `no_access` run `sudo chown -R 1000:1000 data/keys`, `sudo chmod 700 data/keys` and `sudo chmod 600 data/keys/forge-scout.key`, with the numbers of `PUID` and `PGID` and the folder of `KEY_PATH` if you have set them. That folder has to be for forge-scout alone. Then start it again. For `other` the log has more. If you have no good copy, move the file away and start forge-scout, then go on as with `key_file_missing` |
| `settings_unconfirmed` | Somebody has to say that the settings are right, because a backup, a settings file or a new version has changed them. Until then forge-scout deletes nothing by its age, neither history nor older backups | Look at the numbers under **History** and **Backups** in the settings, then confirm them. A program calls `settings.confirm` |
| `store_unreadable` | A file of the store does not open or cannot be read. While that is the file with the accounts, nobody can sign in, so only the metric and the log say it | The `reason` says what helps. `damaged` and `missing`: [take a backup back](backups.md). `no_access`, `full` and `read_only`: the data is as it was, so give the container access to the data folder, make room on the disk or mount it writable, then restart. `newer`: start the newer version that wrote the file. For the others, the log says what to do |
| `store_gone` | The data folder is not in its place any more, because a disk went away or somebody deleted it. forge-scout refuses every save, so nothing counts as saved that is not | Bring the disk or the folder back. If you cannot, restart forge-scout and bring a backup back |
| `store_lost` | The data is gone, and a backup or the key file of it is still there. forge-scout has begun with empty files, and makes no backup of them until somebody has chosen | Look first whether the right disk is mounted, and start again with it. If the data is lost, [bring a backup back](backups.md#if-the-data-is-gone), or set forge-scout up anew |
| `store_damaged` | The data in a file is damaged. forge-scout looks every night | Bring back a backup from before that night |
| `store_saves_failing` | The disk has refused every save for two minutes or longer | Check the disk and who may write to the data folder |
| `store_limit_reached` | A file of the store has reached its limit. New runs are no longer kept, everything else goes on | Give the store more room in the settings, or leave out repositories you do not need |
| `store_limit_near` | A file of the store holds more than four fifths of its limit | The same, before it is full |
| `store_disk_low` | The disk has less room than the file is large | Free some room |
| `settings_invalid` | A stored setting is one that this version does not take, such as after an update. `id` names the section. What rests on it stands still, so no history is deleted by a length that nobody has chosen | Open the section in the settings, and save it |
| `store_log_long` | The log of a file does not get shorter | Check whether the disk is slow, then restart forge-scout |
| `backup_failed` | The last try to make a backup failed. A nightly one is tried again 15 minutes later | Read the log for the cause |
| `backup_folder_gone` | The folder for the backups was not there, such as a share that is not mounted. No backup is made elsewhere | Mount it again, or choose another folder in the app |
| `backup_late` | The nightly backup is two hours late | Read the log for the cause |
| `backup_old_stay` | A backup that is too old could not be removed, so the folder grows | Look at who may write to the folder |
| `tls_root_expiring` | The local root certificate ends within 90 days | Make a new root and trust it on your devices |
| `tls_reissue_failed` | A new serving certificate could not be made. The old one is still served | Read the log for the cause |
| `tls_leaf_file_unwritten` | The serving certificate could not be written to its file | Check the folder `tls` in the data folder |
| `tls_candidate_root_invalid` | The new root you put into the folder does not load | Replace the file |
| `tls_files_failing` | A certificate from another program cannot be used as it is now. The last good one stays in use until it runs out | Look at the file that the fact `file` names. Until then, open forge-scout by its IP address |
| `tls_files_expiring` | A certificate from another program runs out soon, and nobody has renewed it | Renew it there |
| `host_list_refused` | A name in the settings under **Sign-in** is no `https` address, so it counts for nothing | Correct it |
| `host_list_empty` | No name in the settings is a valid one, so forge-scout answers only to its IP address | Correct them |
| `host_setting_refused` | A name for monitoring is no host name, so it counts for nothing | Correct it in the settings under **Proxies, certificate and monitoring** |
| `trusted_proxies_refused` | A trusted proxy is no address or network, so it counts for nothing | Correct it |
| `trusted_proxies_unverifiable` | The networks of the host cannot be read, so no trusted network counts | Name the proxy by its single address |

## Alerting

Load one of the two files, never both, or each alert comes twice:

- [`alerts/promql.yaml`](../alerts/promql.yaml) for a metric store, as [Loading metric alert rules](https://github.com/cplieger/docs/blob/main/docs/monitoring.md#loading-metric-alert-rules) describes.
- [`alerts/logql.yaml`](../alerts/logql.yaml) for Loki's ruler, as [Loading an app's alert rules](https://github.com/cplieger/docs/blob/main/docs/monitoring.md#loading-an-apps-alert-rules) describes. It reads two lines that forge-scout writes every ten minutes, so it needs the log level `info` in the settings. It reads both forms of the log. For a person, the log also has `condition.state.began`, `condition.state.changed` and `condition.state.ended`, with the code, what it means and how long it stood. If you restart forge-scout to put something right, its alert can still come or stay for 25 minutes, because Loki has the lines from before.

The rules for Loki read the label `service_name="forge-scout"`, so the log needs it first. In Grafana Alloy, this rule in the `discovery.relabel` of your Docker containers sets it, and leaves every other container as it is:

```alloy
rule {
  source_labels = ["__meta_docker_container_label_org_opencontainers_image_title"]
  regex         = "(forge-scout)"
  target_label  = "service_name"
}
```

| Alert | Fires when | Severity |
| --- | --- | --- |
| `ForgeScoutDown` | The scrape failed or found no target for 5 minutes. With Loki: no status line for 25 minutes | critical |
| `ForgeScoutStoreFault` | A file of the store or the key file has been gone, damaged, unreadable or refusing saves for 5 minutes | critical |
| `ForgeScoutProblem` | Another condition that stops a part of the work has stood for 30 minutes | warning |
| `ForgeScoutNeedsYou` | A condition that only waits for you has stood for an hour | warning |
| `ForgeScoutReadingStalled` | A reading that was due has not ended 10 minutes after its deadline | warning |
| `ForgeScoutErrorLogged` | forge-scout logged a line at ERROR that no other alert tells of | warning |
| `ForgeScoutRestarting` | forge-scout started again more than three times within an hour | warning |

Two conditions have no alert. `connection_allowance_used` ends by itself within the hour, and `connection_without_encryption` is your choice. Thresholds and the `severity` labels are starting points. Keep the scrape job name that `ForgeScoutDown` names.

## Knowing the app is alive

| Route | Method | Port | Login | Answers |
| --- | --- | --- | --- | --- |
| `/healthz` | `GET`, `HEAD` | 29241 (`OPS_LISTEN_ADDR`) | none. The name has to be an IP address or one entered for monitoring, and loopback is always let in | `200 {"status":"ok"}`, or `503 {"status":"unhealthy","reasons":[...]}` |
| `/metrics` | `GET` | the same port | none. Keep the port on your network | Prometheus text format |

**What healthy means.** The listeners serve, every file of the store opened, no reading and no look at what is wrong hangs, and forge-scout is not starting or stopping. These conditions make it unhealthy too, and `reasons` has their code with what it means:

- forge-scout cannot write where it has to: `store_gone`, `store_saves_failing`, `backup_failed`, `backup_folder_gone`
- its data is gone or cannot be read any more: `store_lost`, `store_unreadable`
- its key file was not the right one when it started: `key_file_missing`, `key_file_foreign`, `key_file_older`, `key_file_unusable`. With `key_file_gone` it stays healthy, because a tool that restarts unhealthy containers would lose the key

It goes on all the same, shows what it has and refuses to save, and it is healthy again a minute or two after the trouble is over. After a failed backup it is healthy again with the next good one. Make one by hand if you do not want to wait for the night. A site that does not answer or refuses the token never makes it unhealthy. That is the condition `connection_unread` or `connection_refused`, with an alert of its own.

**If forge-scout ends by itself.** If nobody can know whether the disk kept a save, forge-scout ends itself with exit code 1. The next start finds the file whole, so give the container a restart policy such as `unless-stopped`. Where the disk keeps failing, forge-scout ends again and again and is up in between, which `ForgeScoutRestarting` notices. Before the first scrape only Docker knows of it: the [container rules](https://github.com/cplieger/docs/blob/main/docs/monitoring.md#container-rules) of the shared guide have a rule for that.

**Docker health.** The image checks itself every 30 seconds with `forge-scout health`, which reads `/healthz` on loopback. Docker marks the container unhealthy after 3 failures. Docker's health status notifies nobody on its own, and Docker does not restart an unhealthy container. Traefik's Docker provider sends nobody to a container that is unhealthy. While forge-scout is, open it by its own port to see what is wrong.

**Who is told.**

| You run | A dead app | A wedged app |
| --- | --- | --- |
| Prometheus with these rules | `ForgeScoutDown` | `ForgeScoutReadingStalled` |
| Loki with these rules | `ForgeScoutDown`, after 25 minutes. The other alerts end 25 minutes after the last line of their own. An uptime prober on `/healthz` is faster | `ForgeScoutReadingStalled` |
| Docker or Unraid only | An uptime prober on `/healthz`, or something that watches Docker health | The same |

**Probing from outside.** Check `GET http://<host>:29241/healthz` and pass on status 200 only. Do not match the body. Use a 5-second timeout, check every 60 seconds and alert after 3 failures. Address forge-scout by its IP address or by a name entered for monitoring, or it refuses the request with a 403. A Kubernetes liveness probe that must ignore readiness uses a `tcpSocket` probe on the port.

## Log lines

The message of a line is a name that never changes, so you can search for it and build an alert on it. What changes stands in fields, and the field `detail` says what to do where the name does not. No line holds a token or a password. Each line about a request names the address it came from.

| Line | Level | What it says |
| --- | --- | --- |
| `app.start.failed` | ERROR | forge-scout could not start, and why |
| `lifecycle.part.ended` | ERROR | A part of forge-scout failed, so it stops now. `stage` names the part |
| `app.run.failed` | ERROR | The last line after that, once everything has stopped |
| `app.restart.wanted` | INFO | forge-scout ends itself with exit code 1, so that a backup can take the place of the data. The container's restart policy starts it again |
| `app.command.refused` | WARN | A command on the server has an argument that it does not take |
| `app.admin.unavailable` | ERROR | The commands for the day nobody can sign in do not work, because their socket cannot be made |
| `app.names.unchanged` | ERROR | No certificate could be made for a new name. forge-scout tries again each minute |
| `app.lines.open` | WARN | Open pages did not let go of their connection in time when forge-scout stopped |
| `condition.state.began`, `condition.state.changed` | ERROR for a problem, WARN for a warning | A [condition](#conditions) is there, or something about it is new |
| `condition.state.stands` | ERROR for a problem, WARN for a warning | It is still there, every ten minutes. `stood_seconds` says for how long |
| `condition.state.ended` | INFO | It is over |
| `status.look.ended` | INFO | How many problems and warnings stand, every ten minutes. It is missing while forge-scout cannot tell |
| `store.data.missing` | ERROR | There is no data, and a backup or the key file in `found` is still there, or a folder for backups does not answer |
| `store.file.open_failed` | ERROR | A file of the store does not open |
| `store.file.unread` | ERROR | A file of the store cannot be read while forge-scout runs |
| `store.key.wrong` | ERROR | The key file is missing, is not the right one or cannot be used. `code` is the [condition](#conditions) |
| `store.key.not_made` | ERROR | `admin new-key` could not make a key file, and why |
| `store.limit.unset` | ERROR | The limit for the size of the store could not be set |
| `store.fresh.failed` | WARN | The store could not note that somebody has set forge-scout up anew after a loss. forge-scout tries again |
| `store.restore.failed` | ERROR | A backup could not take the place of the data, and why |
| `settings.values.unread` | ERROR | The settings cannot be read, so those from before go on |
| `settings.history.unreadable` | WARN | The length of the history cannot be read, so no day of it is deleted |
| `backups.change.asked` | INFO | Somebody asked for something about the backups, such as a new one or the way back to one |
| `backups.settings.unread` | WARN | The number of backups that stay cannot be read, so none is removed |
| `poll.connection.failed` | WARN | A connection could not be read, and why. With `stopped=true` forge-scout does not try again by itself |
| `poll.connection.recovered` | INFO | The connection can be read again |
| `poll.lists.cut` | WARN | Some lists of a site did not come whole |
| `poll.lists.whole` | INFO | They come whole again |
| `poll.owners.empty` | WARN | The site shows the account no repository of an owner you named |
| `poll.round.ended` | DEBUG | One reading of a connection, with what it found |
| `poll.round.unsaved` | WARN | The store did not keep when a connection was read |
| `poll.refusal.unsaved` | WARN | The store did not keep that a site refuses a token, or that it takes it again |
| `poll.connections.unread` | WARN | The connections cannot be read from the store. forge-scout tries again |
| `poll.usage.unsaved` | WARN | What was used of each site's allowance could not be kept for the next start. forge-scout tries again every ten seconds, and says so once |
| `poll.usage.unread` | WARN | What was used of each site's allowance before the start is not known |
| `poll.judge.failed` | WARN | What waits for you could not be worked out after the settings changed |
| `connection.judge.failed` | WARN | The same after a connection was added, changed or removed |
| `connection.person.changed` | INFO | A connection belongs to somebody else now, or to everybody |
| `connection.person.gone` | INFO | Somebody is not here any more, so their connections belong to nobody |
| `view.count.failed` | WARN | The counts for the statistics could not be kept after a reading |
| `act.batch.started`, `act.batch.ended` | INFO | Several actions at once, with how many there are, and how many were done, refused or not sent |
| `act.batch.unchecked` | WARN | Nobody could tell whether the person may still act, so the rest was not sent |
| `act.batch.unwritten` | ERROR | The store did not keep how they went. What was not sent yet is not sent any more. `act.batch.ended` says what was |
| `act.action.crashed` | ERROR | An action ended in a fault of forge-scout |
| `act.log.unwritten` | ERROR, WARN at the start | The store did not keep how an action ended |
| `act.target.unread` | WARN | After an action, whatever came of it, its pull request, issue or run could not be read again |
| `act.offers.unread` | WARN | An action was done, and what can follow it is not known |
| `act.follow.failed` | WARN | How an action went on could not be read from the store or written to it, or the site could not be read after its end. `error` says which. forge-scout tries again |
| `act.follow.unanswered` | DEBUG | How an action went on could not be read at the site. forge-scout looks again |

Other lines come from the libraries forge-scout is built on, and begin with the name of the library, such as `forgeapi.request.ended` or `access.admin.refused`. Two of them tell of a start: `lifecycle.app.started` is the first line of each one, with the version, and `httpserver.ports.opened` has the addresses, once forge-scout answers there.

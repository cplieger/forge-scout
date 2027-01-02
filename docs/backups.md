# Backups

This page covers what forge-scout backs up, where the files go and how you bring one back. It is for whoever runs the server.

## What a backup holds

| In a backup | Not in a backup |
| --- | --- |
| The names of the people and their permissions | Passwords, passkeys, authenticator apps and API keys, so nobody can sign in with what a backup holds |
| Connections with their addresses and owners | The tokens of your sites and the key in `KEY_PATH` |
| Settings but those under **Sign-in** and **Proxies, certificate and monitoring**, what you muted and the log of what was done | Pull requests, issues, runs and findings, which forge-scout reads again |
| The counts of each day for the statistics | The serving certificate |

## When and where

forge-scout makes a backup at its first start and then every night at 2, in the time zone of the settings. You can ask for one at any time, in the app, with `POST /api/backups/make`, or with `docker compose run --rm forge-scout store backup` while forge-scout is stopped. At first it keeps seven of the nights, seven you asked for and three that an API key asked for. You change all of that under **Backups** in the settings. If you choose a smaller number, no backup goes for a day, so you can set a wrong number right.

The files go to `backups` in the data folder, on the same disk as the data. To survive the loss of that disk, mount a folder of another disk or a share at `/backups`:

```yaml
    volumes:
      - "./data:/data"
      - "/mnt/usb/forge-scout:/backups"
```

Then choose the folder in the app, or with `POST /api/backups/move`. The older backups stay where they are. If the folder is not there one night, forge-scout makes no backup elsewhere and says so with the condition `backup_folder_gone`.

## Bring one back on the same server

In the app, choose the backup from the list. That works too while the file with your settings and connections does not open, as long as the accounts do. forge-scout ends and starts again with it, so your compose file needs `restart: unless-stopped` or another policy that starts it. The accounts stay as they are today, and so does the token of each connection that is as it was then. Where somebody has changed its address or whose it is since the backup, or taken an owner off, sign in at that site again. If the file with the connections does not open any more, no token can be taken from it, so sign in at every site again. What was there before is set aside, and you can go back to it from the same page. A site that you had connected after the backup needs its token again then.

The settings come back too, and they can keep less than those you had. So forge-scout asks you once whether they are right, also when you go back to how it was before. Until you have said so, it deletes no history and no older backup.

If the app does not start, use the commands on the server. Stop forge-scout first. If it still runs and says `key_file_gone`, put the key file back before you stop it, or the key is lost:

```sh
docker compose stop forge-scout
docker compose run --rm forge-scout store backups
docker compose run --rm forge-scout store restore NAME NAME
docker compose up -d forge-scout
```

`store backups` lists the names, the newest first. A backup has two files, one with the accounts and one with everything else. Name both. `store back` returns to how it was before. Both end with the settings that count from the next start on.

## If the data is gone

When forge-scout starts and finds no data, but a backup or its key file is still there, it does not take that for a first start. It looks for them in the data folder, in `/backups` and in each folder mounted below it, and the log line `store.data.missing` names what it has found. It is unhealthy, `/healthz` says why, and it makes no nightly backup.

1. Look first whether the right disk is mounted. If it was not, mount it and restart the container. Everything is there again.
2. If the data is lost, stop forge-scout and follow the next part from its second step. Do that before anybody creates an account.

## Bring one back on a new server

1. Mount the folder with the backups and an empty data folder, and do not open the app yet. Once somebody has set it up, the people of the backup stay away. Files you copied with `sudo` belong to root, and forge-scout cannot read them. Give them to the user it runs as with `sudo chown -R 1000:1000 /mnt/usb/forge-scout`, or with the numbers of `PUID` and `PGID` if you have set them.
2. Run the commands above, with `--from=/backups/nas` where the backups are in a folder of their own. Give both commands the folder that the log line `store.data.missing` names in `found`. A program can do the same while forge-scout runs, with the calls below `/api/backups/setup/` and the setup token in the header `X-Auth-Setup-Token`.
3. Start forge-scout, open it by its IP address and create the first account with the name you had in the backup. You are that person again. The page asks for a setup token, which `docker exec forge-scout /forge-scout admin setup-token` prints.
4. Switch the other people on again and give each their permissions and a temporary password.
5. Connect each site again, since no backup holds a token, and add the names you open forge-scout by under **Sign-in**. Under **Backups**, choose the folder for the backups again. Until then they go to the data folder.

## What you delete

What you delete in forge-scout stays in the backups made before, until the last of them is removed. If that is too long, delete these backups in the app.

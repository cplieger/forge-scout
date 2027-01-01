# Connecting your accounts

This page covers what forge-scout needs from GitHub, GitLab, Gitea and Forgejo before you connect an account: a GitHub App or an application of your own, or an access token, and the permissions of each. Read it before you connect your first account, or when forge-scout says that a permission is missing.

You connect an account in one of two ways:

| Way | Where | What forge-scout keeps |
| --- | --- | --- |
| A sign-in with a short code | GitHub, and GitLab 17.9 or newer | a token the site renews by itself |
| An access token you create and paste | all four | that token, until you replace it |

Both act as you: a pull request you merge in forge-scout carries your name at the site. forge-scout encrypts every token before it stores it, and no page and no API answer shows one.

## GitHub with an App of your own

A GitHub App gives forge-scout the permissions below on the repositories you choose, and nothing else. You register it once for each forge-scout. Everybody who uses the same forge-scout can then sign in with it.

### Register the App

1. Open one of these links. GitHub shows its form for a new App, with the permissions below already set:
   - [forge-scout shows and acts](https://github.com/settings/apps/new?url=https://github.com/cplieger/forge-scout&webhook_active=false&actions=write&checks=read&contents=write&issues=write&merge_queues=write&metadata=read&pull_requests=write&secret_scanning_alerts=read&security_events=read&statuses=read&vulnerability_alerts=read&workflows=write)
   - [forge-scout only shows](https://github.com/settings/apps/new?url=https://github.com/cplieger/forge-scout&webhook_active=false&actions=read&checks=read&contents=read&issues=read&merge_queues=read&metadata=read&pull_requests=read&secret_scanning_alerts=read&security_events=read&statuses=read&vulnerability_alerts=read)

   For an App of an organization, replace `settings/apps/new` in the address with `organizations/<its name>/settings/apps/new`.
2. Enter a name nobody on GitHub uses yet, such as `forge-scout` followed by your account's name.
3. Select **Enable Device Flow**, which the link cannot do for you. Without it GitHub refuses the short code.
4. Under **Where can this GitHub App be installed?**, select **Any account** if your repositories belong to more than one account, or if somebody else signs in with this App too. Otherwise keep **Only on this account**. A private App of an organization works for its members.
5. Leave everything else as it is. forge-scout takes no webhooks, and it renews the token before it expires.
6. Click **Create GitHub App**, and copy the **Client ID** from the App's page. You need no client secret and no private key.

| Permission | Access | What forge-scout does with it |
| --- | --- | --- |
| Actions | Read and write | reads workflow runs, runs one again, turns a workflow on |
| Checks | Read-only | shows whether a pull request's checks passed |
| Code scanning alerts | Read-only | shows open alerts |
| Commit statuses | Read-only | shows the checks that other services report |
| Contents | Read and write | reads branches, merges a pull request, now or once its checks passed |
| Dependabot alerts | Read-only | shows open alerts |
| Issues | Read and write | reads, closes and reopens issues and sets their labels |
| Merge queues | Read and write | shows a merge queue and puts a pull request on it |
| Metadata | Read-only | lists repositories. GitHub selects it by itself |
| Pull requests | Read and write | reads, closes, reopens and merges pull requests |
| Secret scanning alerts | Read-only | shows that an alert is open, never the secret. GitHub shows these to administrators of the repository and to security managers alone |
| Workflows | Read and write | merges a pull request that changes a workflow file |

A permission you leave out takes away what its row says, and forge-scout says what is missing. The second link sets **Read-only** in every row and leaves out **Workflows**, which has no such choice: forge-scout then shows all of this and changes nothing. You never get more than your own account may do in a repository.

### Install it and sign in

1. On the App's page, click **Install App**, then **Install** beside each account whose repositories you want to see.
2. Choose **All repositories**, or select some. forge-scout can read any public repository besides these, but it changes only what you select here.
3. In forge-scout, connect `https://github.com` with the client ID. [Using the API](api.md#connect-a-site) has the calls for it.
4. forge-scout shows a short code. Open the page it names, enter the code and confirm.

GitHub ends a sign-in that was not used for six months. forge-scout uses it all the time, so this happens only after a long stop. Sign in again with a new code then.

When you add a permission to the App later, GitHub asks you to accept it: open **Settings**, **Applications**, **Installed GitHub Apps** and review the request. Until you do, the old permissions stay in force.

## GitHub with a token

- **A classic token** with the scopes `repo`, `workflow` and `read:org` can do all of the above. It reaches every repository you can reach.
- **A fine-grained token** belongs to one account's repositories. Give it the permissions in the table above. GitHub offers these tokens no **Checks** permission, so forge-scout does not see the checks of private repositories.

## GitLab

To sign in with a short code, add an application once:

1. In GitLab, open **Edit profile**, **Access**, **Applications** and select **Add new application**. An administrator can add one for the whole instance instead.
2. Enter a name. GitLab asks for a **Redirect URI**, which this sign-in does not use: enter the address of your GitLab.
3. Clear **Confidential**, because forge-scout keeps no application secret.
4. Select the scope `api`, then **Save application**, and copy the **Application ID**.
5. In forge-scout, connect your GitLab with this ID as the client ID, then open the page it names and enter the code.

With a token, create a personal access token with the scope `api`. The scope `read_api` is enough when forge-scout only has to show things.

## Gitea and Forgejo

forge-scout signs in here with an access token. Create one in your account's settings, under **Applications**, with these permissions:

| Permission | Access |
| --- | --- |
| issue | Read and write |
| organization | Read |
| repository | Read and write |
| user | Read |

With **Read** in every row, forge-scout shows everything and changes nothing.

## A server at home

forge-scout connects to an address of a private network only when you say that the server stands in your own network. Only there it accepts `http://`, and the token then crosses that network unencrypted.

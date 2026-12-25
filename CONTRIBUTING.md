# Contributing to forge-scout

The [shared contributing rules](https://github.com/cplieger/.github/blob/main/CONTRIBUTING.md) for commits, releases, synced files and checks apply here.

## How it is built

One direction: read a site, store it, give reasons, serve the list.

| Package | What it does |
| --- | --- |
| `internal/sites` | Asks GitHub, GitLab, Gitea and Forgejo, through [forgeapi](https://github.com/cplieger/forgeapi) alone, and names why something could not be read |
| `internal/reading` | The three readings, pull requests, issues and runs, as background jobs. `judge.go` says when a main branch fails |
| `internal/store` | What is kept, and what can be thrown away and read again |
| `internal/days` | How much there was on each day. It counts what is stored |
| `internal/waiting` | Why something waits. It only looks at what is stored |
| `internal/app` | The calls and the types they answer |

## Rules

- **A list is whole or it is not used.** What could not be read is named in `missing_sources`, never shown as nothing.
- **Nothing is deleted because it was not seen,** unless GitHub counts the list or says so when asked for the entry itself.
- **A reading that began earlier never overwrites one that began later.**
- **Unknown is never shown as passing.**
- A new reason gets its place in the order in `internal/waiting`, a row in the README's table, and a test in `main_test.go` beside a simulated GitHub.
- After a change to a call or to one of its types run `go generate .`, which writes `openapi.json` anew. The app says so in its log when you forget.

The tests need no network: forgeapi brings a simulated site of each kind (`githubtest`, `gitlabtest`, `giteatest`).

#!/usr/bin/env bash
# Plays a day of a real site and says whether forge-scout sees it rightly.
set -euo pipefail
site=$1
work=$(mktemp -d)
pass=$(openssl rand -hex 16)
export FORGE_SCOUT_DATA=$work/data FORGE_SCOUT_HTTPS=127.0.0.1:18443 FORGE_SCOUT_PLAIN=127.0.0.1:18080
mkdir -p "$FORGE_SCOUT_DATA"
bad=0
say() { printf '== %s\n' "$*"; }
scout() { /tmp/forge-scout call "$@"; }
api() { # <method> <path> [json]: the site's own API, as its admin
  local method=$1 path=$2; shift 2
  curl -sS --fail-with-body -X "$method" "${auth[@]}" -H 'Content-Type: application/json' "$base$path" ${1:+-d "$1"}
}
wait_for() { # <seconds> <what> <command...>
  local until=$((SECONDS + $1)) what=$2; shift 2
  until "$@" >/dev/null 2>&1; do
    if [ $SECONDS -gt $until ]; then echo "GAVE UP waiting for $what"; return 1; fi
    sleep 3
  done
  say "$what after ${SECONDS}s"
}
read_all() { scout read_pulls.start '{"id":1}' >/dev/null; scout read_runs.start '{"id":1}' >/dev/null; scout read_issues.start '{"id":1}' >/dev/null; }
lines() { scout waiting.list | jq -r '.items[] | "\(.repository) | \(.title) | \(.reasons | join(" "))"'; }
expect() { # <what> <lines>: within two minutes of reading
  local what=$1 want=$2 got='' until=$((SECONDS + 120))
  while [ $SECONDS -lt $until ]; do
    read_all; sleep 6; got=$(lines)
    if [ "$got" = "$want" ]; then
      say "OK $what"; sleep 4
      scout waiting.list | jq -e 'has("missing_sources")|not' >/dev/null || { bad=1; say "WRONG something is missing: $(scout waiting.list | jq -c .missing_sources) $(scout sites.list | jq -c '.items[]|{pulls,issues,runs}')"; }
      return
    fi
  done
  bad=1; printf '== WRONG %s\n--- want\n%s\n--- got\n%s\n' "$what" "$want" "$got"
  scout waiting.list | jq -c '{as_of,missing_sources,counts}'; scout sites.list | jq -c '.items[]|{pulls,issues,runs}'
}

gitea_like() { # <image> <cli>
  local env=$(echo "$2" | tr a-z A-Z)
  docker run -d --name site --network host -e USER_UID=1000 -e USER_GID=1000 -e "${env}__security__INSTALL_LOCK=true" -e "${env}__server__ROOT_URL=http://localhost:3000/" \
    -e "${env}__server__HTTP_PORT=3000" -e "${env}__server__DISABLE_SSH=true" -e "${env}__actions__ENABLED=true" "$1" >/dev/null
  root=http://localhost:3000; base=$root/api/v1; auth=(-u "ann:$pass")
  wait_for 120 "the site answers" curl -sf $base/version
  curl -s $base/version; echo
  docker exec -u git site "$2" admin user create --username ann --password "$pass" --email ann@example.org --admin --must-change-password=false
  key=$(api POST /users/ann/tokens '{"name":"scout","scopes":["read:repository","read:issue","read:organization","read:user"]}' | jq -r .sha1)
  api POST /orgs '{"username":"tools"}' >/dev/null
  api POST /user/repos '{"name":"bare","auto_init":true,"default_branch":"main"}' >/dev/null
  api PATCH /repos/ann/bare '{"has_pull_requests":false,"has_actions":false,"has_issues":false}' | jq -c '{has_pull_requests,has_actions,has_issues}'
  for repo in user/repos orgs/tools/repos; do api POST /$repo '{"name":"app","auto_init":true,"default_branch":"main","private":true}' >/dev/null; done
}
file() { # <repo> <path> <branch> <new branch or -> <text> [sha]
  local body
  body=$(jq -n --arg c "$(printf '%s' "$5" | base64 -w0)" --arg b "$3" --arg n "$4" --arg s "${6:-}" \
    '{content:$c,branch:$b,message:"a change"} + (if $n=="-" then {} else {new_branch:$n} end) + (if $s=="" then {} else {sha:$s} end)')
  api "$([ -n "${6:-}" ] && echo PUT || echo POST)" "/repos/$1/contents/$2" "$body"
}
runner() { # a runner on this machine, for real runs
  local token url name=$1
  if [ "$name" = gitea ]; then
    token=$(docker exec -u git site gitea actions generate-runner-token | tail -1)
    docker run -d --name runner --network host -e GITEA_INSTANCE_URL=$root -e "GITEA_RUNNER_REGISTRATION_TOKEN=$token" -e GITEA_RUNNER_NAME=here -e GITEA_RUNNER_LABELS=here:host gitea/runner:latest >/dev/null
    sleep 8; docker logs runner >"$work/runner.log" 2>&1
    return
  else
    token=$(docker exec -u git site forgejo actions generate-runner-token | tail -1)
    url=$(curl -sf "https://code.forgejo.org/api/v1/repos/forgejo/runner/releases?limit=5" | jq -r '[.[]|select(.prerelease|not)][0].assets[]|select(.name|test("linux-amd64$")).browser_download_url')
  fi
  say "runner $url"
  curl -sfL -o "$work/runner" "$url"; chmod +x "$work/runner"
  (cd "$work" && ./runner register --no-interactive --instance $root --token "$token" --name here --labels here:host >runner.log 2>&1 && nohup ./runner daemon >>runner.log 2>&1 &)
}
play_gitea() {
  local flow='on: {push: {branches: [main]}}
jobs: {ci: {runs-on: here, steps: [{run: "exit 1"}]}}' sha
  runner "$site"
  sha=$(file tools/app .$site/workflows/ci.yaml main - "$flow" | jq -r .content.sha)
  local n=0 head
  for one in "broken failure" "good success"; do
    set -- $one; n=$((n + 1))
    head=$(file ann/app "$1.txt" main "$1" "$1" | jq -r .commit.sha)
    api POST /repos/ann/app/pulls "{\"title\":\"$1\",\"head\":\"$1\",\"base\":\"main\"}" >/dev/null
    api POST "/repos/ann/app/statuses/$head" "{\"state\":\"$2\",\"context\":\"ci\"}" >/dev/null
  done
  wait_for 180 "the run ended" bash -c "curl -sf -u 'ann:$pass' $base/repos/tools/app/actions/runs | jq -e '.workflow_runs[0].status|test(\"^(failure|completed)\$\")'" || { docker logs runner 2>&1 | tail -20; tail -20 "$work/runner.log"; api GET /repos/tools/app/actions/runs | head -c 1500; }
  api POST /admin/users "{\"username\":\"bob\",\"email\":\"bob@example.org\",\"password\":\"$pass\",\"must_change_password\":false}" >/dev/null
  for repo in ann/app tools/app; do
    api PUT /repos/$repo/collaborators/bob '{"permission":"read"}' >/dev/null
    curl -sS --fail-with-body -u "bob:$pass" -H 'Content-Type: application/json' $base/repos/$repo/issues -d "{\"title\":\"bob asks\"}" | jq -c '{number}'
    api POST /repos/$repo/issues '{"title":"my own"}' >/dev/null
  done
  api PUT /repos/ann/app/collaborators/bob '{"permission":"write"}' >/dev/null
  file ann/app review.txt main review review >/dev/null
  curl -sS --fail-with-body -u "bob:$pass" -H 'Content-Type: application/json' $base/repos/ann/app/pulls -d '{"title":"please review","head":"review","base":"main"}' | jq -c '{number}'
  local n2=$(api GET "/repos/ann/app/pulls?state=open" | jq '.[]|select(.title=="please review").number')
  curl -sS --fail-with-body -u "bob:$pass" -H 'Content-Type: application/json' $base/repos/ann/app/pulls/$n2/requested_reviewers -d '{"reviewers":["ann"]}' | jq -c '.[]|{state,user:.user.login}'
  api POST /repos/ann/app/issues '{"title":"please do","assignees":["ann"]}' | jq -c '{assignees:[.assignees[].login]}'
  asked=$(curl -sS -u "bob:$pass" "$base/repos/ann/app/issues?type=issues&state=open" | jq '.[]|select(.title=="bob asks").number')
  connect "$root" '["ann","tools"]'
  expect "at first" $'tools/app | ci | main_fails\nann/app | broken | checks_fail\nann/app | please review | review_asked from_others ready\nann/app | please do | assigned\nann/app | bob asks | from_others\ntools/app | bob asks | from_others\nann/app | good | ready'
  file tools/app .$site/workflows/ci.yaml main - "${flow/exit 1/exit 0}" "$sha" >/dev/null
  api PATCH /repos/ann/app/pulls/1 '{"state":"closed"}' >/dev/null
  api PATCH "/repos/ann/app/issues/$asked" '{"state":"closed"}' >/dev/null
  expect "repaired and closed" $'ann/app | please review | review_asked from_others ready\nann/app | please do | assigned\ntools/app | bob asks | from_others\nann/app | good | ready'
}
play_gitlab() {
  docker run -d --name site --network host --shm-size 256m -e GITLAB_OMNIBUS_CONFIG="external_url 'http://localhost:8929'; gitlab_rails['initial_root_password']='$pass'; puma['worker_processes']=0; prometheus_monitoring['enable']=false; sidekiq['concurrency']=5; gitlab_kas['enable']=false; registry['enable']=false; gitlab_sshd['enable']=false" gitlab/gitlab-ce:latest >/dev/null
  root=http://localhost:8929; base=$root/api/v4
  wait_for 900 "the site answers" curl -sf $root/-/readiness?all=1 || { docker logs site 2>&1 | tail -30; return 1; }
  local admin=glpat-$(openssl rand -hex 10); key=glpat-$(openssl rand -hex 10)
  docker exec site gitlab-rails runner "
    u = User.find_by_username('root')
    [['$admin', [:api]], ['$key', [:read_api]]].each { |t, s| k = u.personal_access_tokens.build(scopes: s, name: s.join, expires_at: 30.days.from_now); k.set_token(t); k.save! }"
  auth=(-H "PRIVATE-TOKEN: $admin")
  api GET /version; echo
  local group own shared head
  group=$(api POST /groups '{"name":"tools","path":"tools"}' | jq .id)
  own=$(api POST /projects '{"name":"app","initialize_with_readme":true,"default_branch":"main"}' | jq .id)
  shared=$(api POST /projects "{\"name\":\"app\",\"namespace_id\":$group,\"initialize_with_readme\":true,\"default_branch\":\"main\"}" | jq .id)
  api POST /projects '{"name":"bare","initialize_with_readme":true,"default_branch":"main","merge_requests_access_level":"disabled","builds_access_level":"disabled","issues_access_level":"disabled"}' | jq -c '{merge_requests_access_level,builds_access_level}'
  head=$(api GET "/projects/$shared/repository/branches/main" | jq -r .commit.id)
  api POST "/projects/$shared/statuses/$head" '{"state":"failed","ref":"main","name":"ci"}' >/dev/null
  for one in "broken failed" "good success"; do
    set -- $one
    head=$(api POST "/projects/$own/repository/commits" "{\"branch\":\"$1\",\"start_branch\":\"main\",\"commit_message\":\"$1\",\"actions\":[{\"action\":\"create\",\"file_path\":\"$1.txt\",\"content\":\"x\"}]}" | jq -r .id)
    api POST "/projects/$own/merge_requests" "{\"source_branch\":\"$1\",\"target_branch\":\"main\",\"title\":\"$1\"}" >/dev/null
    sleep 5
    api POST "/projects/$own/statuses/$head" "{\"state\":\"$2\",\"ref\":\"$1\",\"name\":\"ci\"}" >/dev/null
  done
  local bob token project
  bob=$(api POST /users "{\"username\":\"bob\",\"name\":\"Bob\",\"email\":\"bob@example.org\",\"password\":\"$(openssl rand -hex 16)\",\"skip_confirmation\":true}" | jq .id)
  token=$(api POST "/users/$bob/personal_access_tokens" "{\"name\":\"ask\",\"scopes\":[\"api\"],\"expires_at\":\"$(date -d +20days +%F)\"}" | jq -r .token)
  for project in $own $shared; do
    api POST "/projects/$project/members" "{\"user_id\":$bob,\"access_level\":20}" >/dev/null
    curl -sS --fail-with-body -H "PRIVATE-TOKEN: $token" -H 'Content-Type: application/json' "$base/projects/$project/issues" -d '{"title":"bob asks"}' | jq -c '{iid}'
    api POST "/projects/$project/issues" '{"title":"my own"}' >/dev/null
  done
  api PUT "/projects/$own/members/$bob" '{"access_level":30}' >/dev/null
  api POST "/projects/$own/repository/commits" '{"branch":"review","start_branch":"main","commit_message":"review","actions":[{"action":"create","file_path":"review.txt","content":"x"}]}' >/dev/null
  curl -sS --fail-with-body -H "PRIVATE-TOKEN: $token" -H 'Content-Type: application/json' "$base/projects/$own/merge_requests" -d '{"source_branch":"review","target_branch":"main","title":"please review","reviewer_ids":[1]}' | jq -c '{iid,reviewers:[.reviewers[].username]}'
  api POST "/projects/$own/issues" '{"title":"please do","assignee_ids":[1]}' | jq -c '{assignees:[.assignees[].username]}'
  connect "$root" '["root","tools"]'
  expect "at first" $'tools/app | Pipeline | main_fails\nroot/app | broken | checks_fail\nroot/app | please review | review_asked from_others ready\nroot/app | please do | assigned\nroot/app | bob asks | from_others\ntools/app | bob asks | from_others\nroot/app | good | ready'
  head=$(api POST "/projects/$shared/repository/commits" '{"branch":"main","commit_message":"repair","actions":[{"action":"create","file_path":"r.txt","content":"x"}]}' | jq -r .id)
  api POST "/projects/$shared/statuses/$head" '{"state":"success","ref":"main","name":"ci"}' >/dev/null
  api PUT "/projects/$own/merge_requests/1" '{"state_event":"close"}' >/dev/null
  api PUT "/projects/$own/issues/1" '{"state_event":"close"}' >/dev/null
  expect "repaired and closed" $'root/app | please review | review_asked from_others ready\nroot/app | please do | assigned\ntools/app | bob asks | from_others\nroot/app | good | ready'
}
connect() { # <address> <accounts>
  nohup /tmp/forge-scout >"$work/scout.log" 2>&1 &
  wait_for 30 "forge-scout runs" /tmp/forge-scout health
  say "an account that is not there"; jq -n --arg k "$key" --arg s "$1" '{server:$s,key:$k,unencrypted:true,accounts:["nobody-here"],try:true}' | { scout sites.connect - || true; } | grep unknown_account || { bad=1; say "WRONG"; }
  say "a wrong key"; jq -n --arg s "$1" '{server:$s,key:"0000000000000000000000000000000000000000",unencrypted:true}' | { scout sites.connect - || true; } | grep site_refuses_key || { bad=1; say "WRONG"; }
  say "connect"; jq -n --arg k "$key" --arg s "$1" --argjson a "$2" '{server:$s,key:$k,unencrypted:true,accounts:$a}' | scout sites.connect -; echo
}

case $site in
gitea) gitea_like gitea/gitea:28.0.0@sha256:a9dc25679ebdd33356242d2e0667cc220043745e8339922879f187c20329a42e gitea; play_gitea ;;
forgejo) gitea_like codeberg.org/forgejo/forgejo:17.0.1@sha256:fcd19ff4ebc85fb098a67e8e1d0d5a84d07dd6e8a23edcfdfd5b71a6178953be forgejo; play_gitea ;;
gitlab) play_gitlab ;;
esac
before=$(lines)
say "the site stops"
docker stop site >/dev/null
read_all; sleep 40
[ "$(lines)" = "$before" ] && say "OK nothing vanished" || { bad=1; say "WRONG the list changed: $(lines)"; }
scout waiting.list | jq -c '{as_of,missing_sources}'
scout problems.list | jq -c '.items[]|[.code,.id]'
grep -F "$key" "$work/scout.log" && { bad=1; say "WRONG the log holds the key"; }
grep '"level":"\(WARN\|ERROR\)"' "$work/scout.log" | cut -c1-400 | sort | uniq -c | sort -rn | head -12
exit $bad

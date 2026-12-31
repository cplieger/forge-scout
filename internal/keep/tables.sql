create table sites(
  id         integer primary key autoincrement,
  kind       text not null check(kind in ('github', 'gitlab', 'gitea')),
  web        text not null unique,
  created_at   integer not null,
  counted_from integer not null,
  runs_until   integer,
  client       text    not null
) strict;

create table connections(
  id         integer primary key autoincrement,
  key        text    not null unique,
  site       integer not null references sites on delete restrict,
  name       text    not null,
  api        text    not null,
  home       integer not null check(home in (0, 1)),
  account    text    not null,
  account_id integer not null,
  binding    integer not null,
  token      text,
  person     integer,
  shared     integer not null check(shared in (0, 1)),
  revision   integer not null,
  created_at integer not null,
  check(shared = 0 or person is null)
) strict;
create index connections_by_site on connections(site);

create table refusals(
  connection integer primary key references connections on delete cascade,
  times      integer not null,
  since_at   integer not null,
  last_at    integer not null,
  reason     text    not null
) strict;

create table connection_owners(
  connection integer not null references connections on delete cascade,
  owner      text    not null,
  primary key(connection, owner)
) strict, without rowid;

create table repositories(
  site           integer not null references sites on delete cascade,
  number         integer not null,
  ref            text    not null,
  path           text    not null,
  default_branch text    not null,
  branches       text    not null,
  chosen_at      integer,
  methods        text    not null,
  url            text    not null,
  archived       integer not null check(archived in (0, 1)),
  left_out       integer not null check(left_out in (0, 1)),
  fork           integer not null check(fork in (0, 1)),
  private        integer not null check(private in (0, 1)),
  asked_at       integer not null,
  workflows_at   integer,
  primary key(site, number)
) strict, without rowid;
create index repositories_by_ref on repositories(site, ref);

create table repository_owners(
  connection integer not null references connections on delete cascade,
  site       integer not null,
  number     integer not null,
  owner      text    not null,
  push       integer not null check(push between 0 and 2),
  quiet      integer not null check(quiet in (0, 1)),
  primary key(connection, number),
  foreign key(site, number) references repositories on delete cascade
) strict, without rowid;
create index repository_owners_by_repository on repository_owners(site, number);
create index repository_owners_quiet on repository_owners(site) where quiet = 1;

create table items(
  id                integer primary key autoincrement,
  site              integer not null references sites on delete cascade,
  repo_ref          text    not null,
  repo_number       integer not null,
  repo              text    not null,
  kind              text    not null check(kind in ('pull_request', 'issue')),
  number            integer not null check(number > 0),
  title             text    not null,
  author            text    not null,
  robot             integer not null check(robot between 0 and 2),
  url               text    not null,
  head              text    not null,
  target            text    not null,
  draft             integer not null check(draft in (0, 1)),
  checks            text    not null,
  mergeable         integer not null check(mergeable between 0 and 2),
  changes_requested integer not null check(changes_requested between 0 and 2),
  by_queue          integer not null check(by_queue between 0 and 2),
  queued            integer not null check(queued between 0 and 2),
  comments          integer not null,
  created_at        integer,
  updated_at        integer,
  word_read         integer not null check(word_read in (0, 1)),
  word_by           text    not null,
  word_at           integer,
  asked_at          integer not null,
  unique(site, repo_ref, kind, number)
) strict;
create index items_by_repository on items(site, repo_number);

create table ended(
  site     integer not null references sites on delete cascade,
  repo_ref text    not null,
  kind     text    not null,
  number   integer not null,
  asked_at integer not null,
  primary key(site, repo_ref, kind, number)
) strict, without rowid;

create table item_labels(
  item integer not null references items on delete cascade,
  name text    not null,
  primary key(item, name)
) strict, without rowid;

create table kept(
  connection integer not null references connections on delete cascade,
  item       integer not null references items on delete cascade,
  owner      text    not null,
  listed     integer not null check(listed in (0, 1)),
  opened     integer not null check(opened in (0, 1)),
  assigned   integer not null check(assigned in (0, 1)),
  review     integer not null check(review in (0, 1)),
  lost_at    integer,
  hidden     integer not null check(hidden in (0, 1)),
  quiet      integer not null check(quiet between 0 and 2),
  primary key(connection, item),
  check(listed + opened + assigned + review > 0)
) strict, without rowid;
create index kept_by_item on kept(item);
create index kept_quiet on kept(connection) where quiet > 0;

create table reads(
  connection     integer not null references connections on delete cascade,
  list           text    not null,
  asked_at       integer not null,
  first_whole_at integer,
  whole_at       integer,
  cut            text    not null,
  since_at       integer,
  primary key(connection, list)
) strict, without rowid;

create table runs(
  site       integer not null,
  repository integer not null,
  id         integer not null,
  number     integer not null,
  workflow   text    not null,
  name       text    not null,
  branch     text    not null,
  head       text    not null,
  url        text    not null,
  started_by text    not null check(started_by in ('other', 'push', 'schedule', 'manual', 'pull_request', 'merge_queue')),
  verdict    text    not null,
  waiting    integer not null check(waiting in (0, 1)),
  version    integer not null check(version in (0, 1)),
  created_at integer,
  started_at integer,
  took_ms    integer,
  judged     text    not null check(judged in ('', 'passing', 'failing')),
  judged_at  integer,
  asked_at   integer not null,
  primary key(site, repository, id),
  foreign key(site, repository) references repositories on delete cascade
) strict, without rowid;
create index runs_by_line on runs(site, repository, workflow, branch, started_at);
create index runs_pending on runs(site, repository, workflow, branch) where verdict = 'pending';

create table workflows(
  site       integer not null,
  repository integer not null,
  id         integer not null,
  path       text    not null,
  name       text    not null,
  url        text    not null,
  state      text    not null check(state in ('on', 'off_inactivity', 'off_by_person', 'off_fork', 'deleted', 'other')),
  primary key(site, repository, id),
  foreign key(site, repository) references repositories on delete cascade
) strict, without rowid;

create table workflow_off_since(
  site       integer not null references sites on delete cascade,
  repository integer not null,
  workflow   integer not null,
  since_at   integer,
  primary key(site, repository, workflow)
) strict, without rowid;

create table run_walks(
  connection integer not null references connections on delete cascade,
  site       integer not null,
  repository integer not null,
  since_at   integer not null,
  primary key(connection, repository),
  foreign key(site, repository) references repositories on delete cascade
) strict, without rowid;
create index run_walks_by_repository on run_walks(site, repository);

create table findings(
  site       integer not null,
  repository integer not null,
  kind       text    not null check(kind in ('code', 'dependency', 'secret')),
  id         text    not null,
  tool       text    not null,
  rule       text    not null,
  title      text    not null,
  place      text    not null,
  package    text    not null,
  url        text    not null,
  severity   text    not null check(severity in ('critical', 'high', 'medium', 'low', 'info', 'unknown')),
  rated      integer not null check(rated in (0, 1)),
  leaked     integer not null check(leaked in (0, 1)),
  works      integer not null check(works between 0 and 2),
  quiet      integer not null check(quiet in (0, 1)),
  created_at integer,
  updated_at integer,
  primary key(site, repository, kind, id),
  foreign key(site, repository) references repositories on delete cascade
) strict, without rowid;

create table waiting(
  id         integer primary key autoincrement,
  site       integer not null references sites on delete cascade,
  reason     text    not null,
  band       integer not null check(band between 1 and 3),
  item       integer references items on delete cascade,
  repository integer not null,
  workflow   text    not null,
  branch     text    not null,
  head       text    not null,
  finding    text    not null,
  run        integer not null,
  since_at   integer,
  up_at      integer,
  mark       text    not null,
  person     integer
) strict;
create unique index waiting_items on waiting(item, reason, ifnull(person, 0)) where item is not null;
create unique index waiting_lines on waiting(site, repository, workflow, branch, head, finding, reason) where item is null;
create index waiting_by_band on waiting(site, band, since_at, id);

create table mutes(
  id         integer primary key autoincrement,
  site       integer not null references sites on delete cascade,
  reason     text    not null,
  repository integer not null,
  kind       text    not null,
  number     integer not null,
  workflow   text    not null,
  branch     text    not null,
  head       text    not null,
  finding    text    not null,
  mark       text    not null,
  muted_by   text    not null,
  muted_at   integer not null,
  gone_at    integer,
  person     integer
) strict;
create unique index mutes_by_line on mutes(site, repository, kind, number, workflow, branch, head, finding, reason, ifnull(person, 0));

create table actions(
  id          integer primary key autoincrement,
  site        integer not null references sites on delete cascade,
  web         text    not null,
  connection  text    not null,
  what        text    not null,
  repository  integer not null,
  ref         text    not null,
  path        text    not null,
  kind        text    not null,
  number      integer not null,
  title       text    not null,
  url         text    not null,
  detail      text    not null,
  who         text    not null,
  began_at    integer not null,
  ended_at    integer,
  result      text    not null check(result in ('pending', 'done', 'refused', 'unknown')),
  reason      text    not null,
  ticket      text    not null,
  by_queue    integer not null check(by_queue in (0, 1)),
  person      integer
) strict;
create index actions_by_target on actions(site, repository, kind, number, id);

create table counted_workflows(
  id         integer primary key autoincrement,
  site       integer not null references sites on delete cascade,
  repository integer not null,
  path       text    not null,
  name       text    not null,
  unique(site, repository, path)
) strict;

create table counted_runs(
  site       integer not null references sites on delete cascade,
  repository integer not null,
  id         integer not null,
  started_at integer not null,
  verdict    text    not null,
  judges     integer not null check(judges in (0, 1)),
  workflow   integer not null references counted_workflows on delete restrict,
  took_ms    integer,
  repaired   integer not null check(repaired in (0, 1)),
  primary key(site, repository, id)
) strict, without rowid;
create index counted_runs_by_time on counted_runs(started_at, site, repository, verdict, judges);
create index counted_runs_timed on counted_runs(started_at, workflow, took_ms, repaired) where judges = 1;
create index counted_runs_by_workflow on counted_runs(workflow);

create table counted_repositories(
  site   integer not null references sites on delete cascade,
  number integer not null,
  path   text    not null,
  primary key(site, number)
) strict, without rowid;

create table open_counts(
  site       integer not null references sites on delete cascade,
  person     integer not null,
  counted_at integer not null,
  pulls      integer not null,
  issues     integer not null,
  waiting    integer not null,
  pulls_7    integer not null,
  pulls_30   integer not null,
  pulls_90   integer not null,
  issues_7   integer not null,
  issues_30  integer not null,
  issues_90  integer not null,
  critical   integer not null,
  high       integer not null,
  medium     integer not null,
  low        integer not null,
  info       integer not null,
  unknown    integer not null,
  primary key(site, person, counted_at)
) strict, without rowid;

create table batches(
  id        integer primary key autoincrement,
  kind      text    not null,
  verb      text    not null,
  who       text    not null,
  owner     text    not null,
  began_at  integer not null,
  ended_at  integer,
  state     text    not null check(state in ('running', 'done', 'cancelled', 'interrupted')),
  reason    text    not null
) strict;

create table steps(
  batch  integer not null references batches(id) on delete cascade,
  place  integer not null,
  kind   text    not null,
  target text    not null,
  action integer not null,
  result text    not null check(result in ('not_sent', 'refused')),
  reason text    not null,
  primary key(batch, place)
) strict, without rowid;

create table marks(
  person  integer primary key,
  seen_at integer not null
) strict;

create table usage(
  site    text    not null,
  kind    integer not null,
  account integer not null,
  pool    text    not null,
  minute  integer not null,
  calls   integer not null,
  primary key(site, kind, account, pool, minute)
) strict, without rowid;

create table queue_places(
  site       integer not null references sites on delete cascade,
  repository integer not null,
  number     integer not null check(number > 0),
  connection integer not null references connections on delete cascade,
  ref        text    not null,
  path       text    not null,
  branch     text    not null,
  state      text    not null check(state in ('waiting', 'checking', 'mergeable', 'unmergeable', 'locked', 'merging', 'unknown')),
  position   integer not null check(position >= 0),
  entered_at integer not null,
  entered_by text    not null,
  merges_in  integer,
  head       text    not null,
  asked_at   integer not null,
  primary key(site, repository, number)
) strict, without rowid;
create index queue_places_by_connection on queue_places(connection);

create table queue_departures(
  id         integer primary key autoincrement,
  site       integer not null references sites on delete cascade,
  repository integer not null,
  path       text    not null,
  number     integer not null check(number > 0),
  branch     text    not null,
  head       text    not null,
  merged     integer not null check(merged in (0, 1)),
  entered_at integer not null,
  left_at    integer not null,
  person     integer,
  unique(site, repository, number, entered_at)
) strict;
create index queue_departures_by_time on queue_departures(left_at);

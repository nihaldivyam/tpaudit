# tpaudit

A small Go program that searches the Teleport audit log and writes matching events to stdout as newline-delimited JSON.

```
$ tpaudit -from 2026-01-15T00:00:00Z -to 2026-01-16T00:00:00Z -kinds exec 2>/dev/null \
    | jq -r '[.time, .user, .kubernetes_pod_name, .command] | @tsv'
2026-01-15T10:06:09Z  alice  api-mongo-0    cat /data/db/.bash_history
2026-01-15T11:22:03Z  bob    api-worker-2   ps aux
```

## Why this exists

Teleport records every session, exec, database connection and certificate it issues. Getting at those records from a terminal is harder than it should be.

`tsh recordings ls` and `tctl recordings ls` list session *recordings*, and under the stock `access` role they only return sessions you were part of. If you are looking into what a colleague did, you get an empty table, which looks identical to nothing having happened. `tctl` has no audit search command; `tctl audit query` is the Enterprise Access Monitoring feature and needs Athena behind it. That leaves the web UI, which you can't pipe into `jq`.

tpaudit calls `SearchEvents`, the same RPC the web UI's audit log page uses, with the certificates `tsh login` already put in `~/.tsh`.

## Install

```
go install github.com/nihaldivyam/tpaudit@latest
```

or

```
git clone https://github.com/nihaldivyam/tpaudit
cd tpaudit
go build -ldflags "-X main.version=$(git describe --tags)" -o tpaudit .
```

Needs Go 1.26.5, which is the floor the Teleport API module sets. Older toolchains from 1.21 on will download it for you.

## Use

Log in first. tpaudit has no credentials of its own.

```
tsh login --proxy=teleport.example.com:443
tpaudit -from 2026-01-15T00:00:00Z -to 2026-01-16T00:00:00Z -kinds exec
```

Events go to stdout, the `total events: N` summary to stderr. Redirect stderr when piping.

### Flags

```
-from    start of range, RFC3339 UTC (required)
-to      end of range, RFC3339 UTC (required)
-kinds   comma-separated event types; empty means all
-limit   maximum events to emit (default 1000)
-order   asc or desc by event time (default asc)
-search  server-side free-text filter
-proxy   proxy address; falls back to $TELEPORT_PROXY, then your tsh profile
-version print version and exit
```

Types you'll want most: `exec`, `session.start`, `session.end`, `kube.request`, `cert.create`, `user.login`, `db.session.start`, `scp`.

## Recipes

Find who ran a given command in a pod:

```
tpaudit -from 2026-01-15T00:00:00Z -to 2026-01-16T00:00:00Z -kinds exec -limit 50000 2>/dev/null \
  | jq -r 'select(.command | test("\\.bash_history"))
           | [.time, .user, .kubernetes_cluster, .kubernetes_pod_name, .command] | @tsv'
```

A day of execs as a table:

```
tpaudit -from 2026-01-15T00:00:00Z -to 2026-01-16T00:00:00Z -kinds exec -limit 50000 2>/dev/null \
  | jq -r '[.time, .user, .kubernetes_cluster, .kubernetes_pod_name, .command] | @tsv' \
  | column -t -s$'\t'
```

See what a window actually contains before you start filtering:

```
tpaudit -from 2026-01-15T09:00:00Z -to 2026-01-15T10:00:00Z -limit 50000 2>/dev/null \
  | jq -r .event | sort | uniq -c | sort -rn
```

Logins from outside the office range:

```
tpaudit -from 2026-01-01T00:00:00Z -to 2026-02-01T00:00:00Z -kinds user.login -limit 50000 2>/dev/null \
  | jq -r 'select(."addr.remote" | startswith("10.") | not) | [.time, .user, ."addr.remote"] | @tsv'
```

One event in full. Worth doing for anything you intend to quote in a write-up, since the record carries the cluster labels, session ID, source address and the roles that were in effect:

```
tpaudit -from 2026-01-15T10:06:00Z -to 2026-01-15T10:07:00Z -kinds exec 2>/dev/null \
  | python3 -m json.tool --json-lines
```

## Things that will catch you out

`-search` matches any of the words you give it, not the phrase. Search for a pod named `api-mongo-0` and you also get everything matching `api` or `mongo`. It is useful for cutting a huge range down to something manageable and useless for precision. Filter locally instead.

`-from` and `-to` are UTC and want the trailing `Z`. Convert before you query: an alert stamped 12:06 CEST is `10:06:00Z`.

The auth server refuses a per-request limit over 1000 instead of clamping it, so tpaudit pages at 1000 internally and stops when it has emitted `-limit` events. Set `-limit` to whatever you need.

Pod names repeat across clusters. QA and production will happily both run `api-mongo-0`, and an alert that only carries a pod name tells you nothing about which one it was. Read `kubernetes_cluster` and `kubernetes_labels` off the event.

## Permissions

You need `list` and `read` on `event`. The preset `access` role has it:

```yaml
spec:
  allow:
    rules:
      - resources: [event]
        verbs: [list, read]
```

Check yours with `tctl get role/<name> --format=yaml`. Session recording access is a separate rule and is usually scoped to sessions you took part in, which is why `tsh recordings ls` can come up empty while tpaudit still finds the events.

## License

MIT.

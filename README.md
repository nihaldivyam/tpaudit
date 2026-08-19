# tpaudit

Search the [Teleport](https://goteleport.com/) audit log from the command line. Emits newline-delimited JSON, so you can pipe it into `jq`, `python3`, or anything else.

## Why

Teleport records every SSH session, `kubectl exec`, database connection and certificate issuance in its audit log — but the bundled CLIs make it awkward to *query*:

- `tsh recordings ls` and `tctl recordings ls` list **session recordings**, and under the default `access` role they return only sessions **you participated in**. Investigating what somebody else did returns an empty table, which reads exactly like "nothing happened".
- `tctl` has **no general audit-event search** command at all. (`tctl audit query` is the Enterprise Access Monitoring feature, backed by Athena — a different thing entirely.)
- The web UI can search the log, but you cannot pipe a browser into `jq`.

`tpaudit` calls the same `SearchEvents` RPC the web UI's Audit Log page uses, reusing the certificates `tsh login` already wrote to `~/.tsh`.

## Install

```bash
go install github.com/nihaldivyam/tpaudit@latest
```

Or build from source:

```bash
git clone https://github.com/nihaldivyam/tpaudit
cd tpaudit
go build -o tpaudit .
```

Requires Go 1.26.5 or newer — that is the floor set by the Teleport API module. If your `go` is older but at least 1.21, the toolchain will fetch the right version automatically.

## Usage

Log in first — `tpaudit` has no credentials of its own:

```bash
tsh login --proxy=teleport.example.com:443
```

Then:

```bash
tpaudit -from 2026-01-15T00:00:00Z -to 2026-01-16T00:00:00Z -kinds exec
```

```
{"event":"exec","time":"2026-01-15T10:06:09.431Z","user":"alice","command":"cat /etc/passwd", ...}
{"event":"exec","time":"2026-01-15T11:22:03.117Z","user":"bob","command":"ps aux", ...}
total events: 2
```

Events go to **stdout**; the `total events` summary goes to **stderr**, so add `2>/dev/null` when piping.

### Flags

| Flag | Description |
|---|---|
| `-from` | Start of range, RFC3339 UTC. **Required.** |
| `-to` | End of range, RFC3339 UTC. **Required.** |
| `-kinds` | Comma-separated event types. Empty means all. |
| `-limit` | Max events to emit in total. Default 1000. |
| `-order` | `asc` (default) or `desc`, by event time. |
| `-search` | Server-side free-text filter. See the caveat below. |
| `-proxy` | Proxy address. Defaults to `$TELEPORT_PROXY`, then your active `tsh` profile. |

Common event types: `exec`, `session.start`, `session.end`, `kube.request`, `cert.create`, `user.login`, `db.session.start`, `port`, `scp`.

## Examples

**Who ran a particular command inside a Kubernetes pod?**

```bash
tpaudit -from 2026-01-15T00:00:00Z -to 2026-01-16T00:00:00Z -kinds exec -limit 50000 2>/dev/null \
| jq -r 'select(.command | test("\\.bash_history"))
         | [.time, .user, .kubernetes_cluster, .kubernetes_pod_name, .command] | @tsv'
```

**Every `exec` in a day, as a readable table:**

```bash
tpaudit -from 2026-01-15T00:00:00Z -to 2026-01-16T00:00:00Z -kinds exec -limit 50000 2>/dev/null \
| jq -r '[.time, .user, .kubernetes_cluster, .kubernetes_pod_name, .command] | @tsv' \
| column -t -s$'\t'
```

**Count events by type, to see what a window contains:**

```bash
tpaudit -from 2026-01-15T09:00:00Z -to 2026-01-15T10:00:00Z -limit 50000 2>/dev/null \
| jq -r .event | sort | uniq -c | sort -rn
```

**Logins from outside an expected network:**

```bash
tpaudit -from 2026-01-01T00:00:00Z -to 2026-02-01T00:00:00Z -kinds user.login -limit 50000 2>/dev/null \
| jq -r 'select(."addr.remote" | startswith("10.") | not) | [.time, .user, ."addr.remote"] | @tsv'
```

**Full record for one event, pretty-printed** — useful for an incident write-up, since it carries the cluster labels, session ID, source address and the roles in effect:

```bash
tpaudit -from 2026-01-15T10:06:00Z -to 2026-01-15T10:07:00Z -kinds exec 2>/dev/null \
| python3 -m json.tool --json-lines
```

## Notes and gotchas

**`-search` is a trap.** The server-side filter matches events containing *any* of the supplied words, not the phrase. Searching for a pod name like `web-app-mongo-0` also returns events matching `web`, `app` or `mongo`. Pull a superset and filter locally with `jq` instead.

**Timestamps are UTC.** `-from` and `-to` must be RFC3339 with a `Z`. If your alert is in local time, convert first — an alert at 12:06 CEST is `10:06:00Z`.

**Paging is automatic.** The auth server rejects a per-request limit above 1000 outright rather than clamping it, so `tpaudit` pages internally at 1000 and stops once `-limit` events have been emitted. Set `-limit` as high as you need.

**Pod names repeat across clusters.** A QA and a production cluster commonly run identically-named pods. Always read `kubernetes_cluster` and `kubernetes_labels` off the event rather than assuming which cluster an alert came from.

## Permissions

You need `list` and `read` on the `event` resource. Teleport's preset `access` role includes this:

```yaml
spec:
  allow:
    rules:
      - resources: [event]
        verbs: [list, read]
```

Check what you have with `tctl get role/<name> --format=yaml`. Note that session-recording access is governed separately and is typically scoped to sessions you took part in — which is why `tsh recordings ls` can come back empty while `tpaudit` still finds the events.

## License

MIT — see [LICENSE](LICENSE).

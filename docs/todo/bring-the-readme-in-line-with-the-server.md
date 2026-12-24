# Bring the README in line with the server

The [README](../../README.md) disagrees with the code in several places, and leaves out settings and endpoints that
exist.

Wrong:

- **`LISTEN_ADDRESS`** ([README line 212](../../README.md#L212)). The server reads `LISTEN_ADDR`
  ([`server.go` line 114](../../src/pkg/server/server.go#L114)). Setting `LISTEN_ADDRESS=127.0.0.1` does nothing, and
  the server still listens on every interface, which matters for an API the README says has no authentication.
- **"Each group is an array of commands to execute in parallel"** ([line 123](../../README.md#L123)).
  [`Program.Run`](../../src/pkg/api/program.go#L103-L121) sends a group's commands one at a time, waiting for each
  reply, then waits `commandIntervalMillis` before the next group. A group is a set of commands with no pause between
  them, not a parallel one.
- **`"(ad-hoc)"`** ([line 202](../../README.md#L202)). The slug is `[ad-hoc]`
  ([`run.go` line 81](../../src/pkg/server/run.go#L81)), as the example above it shows.
- **Image tags "tagged with the date they were released, e.g. 20250913"** ([line 223](../../README.md#L223)).
  [`docker-publish.yml`](../../.github/workflows/docker-publish.yml#L114) tags each publish with a UTC timestamp,
  `date -u +%Y%m%d%H%M%S` (the latest on Docker Hub is `20261220145413`).

Missing:

- `ALLOW_ORIGIN`, the CORS origin, default `*` ([`server.go` line 38](../../src/pkg/server/server.go#L38)).
- `/run`'s `debug=true` and `ignoreBody=true` query parameters, and that it takes `GET` as well as `POST`
  ([`server.go`](../../src/pkg/server/server.go) `Start`).
- The program fields `loops` (default 1) and `debug`. `loops` is in the example but never described.
- The web page at `/` (buttons for the stored programs) and the Swagger UI at `/swagger/`.

The chasing example's relay numbers are already covered by
[Reject out-of-range relay numbers](reject-out-of-range-relay-numbers.md), and the one-off `docker run` command by
[Fix the CLI's piped input and exit status](fix-the-clis-piped-input-and-exit-status.md).

## Fix

Correct the four wrong statements, keeping `LISTEN_ADDR` as the variable's name (renaming it would break existing
deployments). Add the missing settings, parameters, fields and pages to the sections they belong in.

## Check

Every `os.Getenv` name in `src/` appears in the README's Environment Variables section, and nothing else does; the
README's description of a command group, the ad-hoc slug and the tag format match the code and workflow lines above.

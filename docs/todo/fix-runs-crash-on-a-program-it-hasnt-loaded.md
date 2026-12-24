# Fix /run's crash on a program it hasn't loaded

`POST /run?program=<slug>` panics whenever the slug isn't in the registry yet: a program file added after the server
started, or a slug with no file at all. The client gets no response, just a closed connection.

[`getNamedPrograms`](../../src/pkg/server/run.go#L120-L145) looks the slug up, and if it isn't there, calls
`LoadNewProgramFromDisk` but throws away the program it returns
([line 125](../../src/pkg/server/run.go#L125)). `program` is still the `nil` from the failed lookup, and it's passed
to `ReloadProgramFromDiskIfNewer` ([line 132](../../src/pkg/server/run.go#L132)), which reads `program.Path`
([load.go line 89](../../src/pkg/server/registry/load.go#L89)): a nil pointer dereference. `LoadNewProgramFromDisk`
also returns `nil, nil` when no file matches, so the 404 the handler's docs promise is never sent.

Against a local server with an empty program directory:

```text
POST /run?program=nope             -> empty reply (http: panic serving ... ReloadProgramFromDiskIfNewer)
add late.json, POST ?program=late  -> empty reply, same panic (the program is stored, though)
POST ?program=late again           -> 200
```

So a newly added program fails its first run, which for the doorbell means a press that doesn't ring.

Two smaller problems in the same handler:

- A successful `/run` is sent as `Content-Type: text/plain; charset=utf-8`, because
  [`handleRun`](../../src/pkg/server/run.go#L110-L111) calls `WriteHeader` before setting the header, and headers set
  after that are ignored. `RespondWithError` does it in the right order.
- A request with no body and no `program` gets a 500, "Internal error: no programs to run"
  ([line 97](../../src/pkg/server/run.go#L97)). It's the client's mistake, so it should be a 400.

## Fix

In `getNamedPrograms`, use the program `LoadNewProgramFromDisk` returns, and answer 404 when it returns `nil` (no file
for that slug). Only call `ReloadProgramFromDiskIfNewer` for a program that came from the registry. Set
`Content-Type` before `WriteHeader` in `handleRun`, and make the empty request a 400.

## Check

New tests for the handler (there are none for `pkg/server` yet), using `httptest` and a temporary program directory:
an unknown slug gets a 404 with an error body; a file added after startup runs on the first request; a successful run
has `Content-Type: application/json`; and an empty request gets a 400.

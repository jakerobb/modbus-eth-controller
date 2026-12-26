# Read the program registry under its lock in /programs

`GET /programs` reads the program registry's map without the registry's lock, while `/run` can write to that map at the
same time.

[`Registry`](../../src/pkg/server/registry/registry.go) guards `Programs` with a `sync.RWMutex`, and `GetProgram`,
`StoreProgram` and `Size` all take it. [`handlePrograms`](../../src/pkg/server/programs.go#L26-L35) doesn't: it
passes `server.Registry.Programs` straight to `json.Encoder.Encode` ([line 31](../../src/pkg/server/programs.go#L31)),
which ranges over the map with no lock held. The map is written whenever:

- `/run` names a program whose file has changed since it was loaded (`ReloadProgramFromDiskIfNewer` calls
  `StoreProgram`);
- `/run` names a program whose file was added after startup (`LoadNewProgramFromDisk`);
- another `/programs` request loads a newly added file (`LoadProgramsFromDir`).

If one of those writes lands while `/programs` is encoding, Go can stop the whole process with "concurrent map
iteration and map write", a fatal error that net/http can't recover from. The doorbell and every other program are then
down until Kubernetes restarts the pod.

A throwaway test showed it. It ran `handlePrograms` in one goroutine and, in another, bumped a program file's mtime and
called `getNamedPrograms` for it, 200 times each. Under `go test -race` it reported data races between
`registry.go:31` (`StoreProgram`'s write) and `programs.go:31` (the encode). Without `-race` it's a matter of timing, so
it's rare, but it gets likelier as programs are edited while something polls `/programs`.

## Fix

Give `Registry` a method that copies the map under `RLock`, such as `All() map[string]*api.Program`, and encode that
copy in `handlePrograms`. Then unexport the field (`programs`), so nothing outside the package can get at the map
without the lock. The field's `json:"status"` tag goes with it: nothing encodes `Registry` directly.

## Check

A test in `pkg/server` that runs `/programs` and a `/run` of a program whose file has just been touched in parallel,
using `httptest` and a temporary program directory, passes under `go test -race ./...`. It's worth adding `-race` to
the test step in [`ci.yml`](../../.github/workflows/ci.yml), so a regression fails CI. That workflow is shared with the
other Go repos, so change it in all four.

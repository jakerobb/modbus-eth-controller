# Guard the relay-count cache and the transaction counter

Two package-level variables in `pkg/modbus` are shared by every HTTP request, and nothing guards either one:

- [`RelayCountCache`](../../src/pkg/modbus/relay-count.go#L12), a plain `map[string]uint16`. `GetRelayCount` reads it
  ([line 15](../../src/pkg/modbus/relay-count.go#L15)) and, the first time it sees an address, writes it
  ([line 22](../../src/pkg/modbus/relay-count.go#L22)).
- [`lastTransactionId`](../../src/pkg/modbus/message.go#L15), which
  [`NextTransactionId`](../../src/pkg/modbus/message.go#L60-L63) increments with a plain read and write.

net/http runs each request in its own goroutine, and both `/status` ([`status.go`](../../src/pkg/server/status.go#L30))
and `/run` (through `collectRelayStates`, [`run.go`](../../src/pkg/server/run.go#L189)) call `GetStatus`, which calls
`GetRelayCount`. Every `Send` takes a transaction ID. So two requests at once, such as two doorbell presses, or `/run`
while something reads `/status`, use both variables from two goroutines.

The map is the dangerous one. A write racing a read or another write is a fatal runtime error in Go ("concurrent map
writes"), not a panic, so net/http can't recover from it. The process exits, and the doorbell is down until Kubernetes
restarts the pod. It can only happen while the cache is filling, so after every restart, and for every new `address`
that `/status` is given. Duplicate transaction IDs matter less: each request has its own connection. It's still a data
race.

A throwaway test showed it. It called `GetStatus` from 8 goroutines against 4 stub devices (`startStubDevice` in
`read-coils_test.go`). Under `go test -race`, it reported races on `relay-count.go:22` (the map write) and
`message.go:61` (the counter).

## Fix

- Put the cache behind a `sync.RWMutex`, or use a `sync.Map`. Unexport it while you're there, so nothing outside the
  package can touch it unguarded. Two requests can still both discover the same device's relay count; that's harmless,
  just a few extra requests. Hold the lock only around the map access, not around the discovery's network calls.
- Make the counter a `sync/atomic` `atomic.Uint32` (or `Uint64`), and truncate it to `uint16` when building the header,
  so it wraps as it does now.

## Check

A test in `pkg/modbus` that calls `GetStatus` from several goroutines against a few stub devices passes under
`go test -race ./...`. [Read the program registry under its lock in /programs](read-the-program-registry-under-its-lock-in-programs.md)
also proposes adding `-race` to the test step in [`ci.yml`](../../.github/workflows/ci.yml). With that in place, this
test guards against a regression.

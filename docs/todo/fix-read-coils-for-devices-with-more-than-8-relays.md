# Fix Read Coils for devices with more than 8 relays

`GET /status` (and the `status` field of every `/run` response) fails on any device with more than 8 relays, although
the [README](../../README.md) says devices with 1 to 65536 coils are supported.

[`GetStatus`](../../src/pkg/modbus/modbus.go#L34) reads every coil in one Read Coils request, and
[`ReadCoils.ValidateResponse`](../../src/pkg/modbus/read-coils.go#L46-L51) rejects any reply longer than one data byte.
`response.Data` starts at the function code (it's what [`checkForException`](../../src/pkg/modbus/message.go#L131)
reads as `Data[0]`), so a Read Coils reply is: function code, byte count, then `ceil(quantity/8)` bytes of coil bits.
`ValidateResponse` gets two things wrong:

- it checks `responseData[1]`, the byte count, against the function code `0x01`, which only passes when the byte count
  happens to be 1;
- it requires `len(responseData) == 3`, which only holds for 1 to 8 coils (and its message says "expected 4").

Calling it with a well-formed reply gives:

```
quantity 8:  <nil>
quantity 16: unexpected function code: 02; expected 01
             response data length is 4, expected 4
quantity 30: unexpected function code: 04; expected 01
             response data length is 6, expected 4
```

The 8-relay Waveshare board works only because its coils fit in one byte; a board with more channels doesn't. Relay
discovery reads one coil at a time, so it isn't affected. `ParseResponse` already reads the bits from the right offsets.
The package has no tests, which is how this went unnoticed.

## Fix

In `ValidateResponse`, check `responseData[0]` against the function code, check that `responseData[1]` equals
`(Quantity+7)/8`, and check that `len(responseData) == 2 + int(responseData[1])`. Add `read-coils_test.go` covering
those cases, plus a malformed reply (byte count disagreeing with the length) and an exception reply.

## Check

The new tests pass for quantities 1, 8, 9, 16 and 30, and a `/status` call against a device (or a stub Modbus server
in a test) with more than 8 coils returns every coil's state.

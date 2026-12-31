# Reject short replies instead of panicking

A reply from a device that's shorter than its function code needs crashes the request with an index out of range,
instead of returning an error.

[`ReadResponse`](../../src/pkg/modbus/response.go#L43) reads `Length - 1` bytes of data after the 7-byte header, and
[`Send`](../../src/pkg/modbus/message.go#L125) checks only that the header's length matches what was read. It then calls
[`checkForException`](../../src/pkg/modbus/message.go#L157-L167), which indexes the data without checking its length:

- `response.Data[0]` ([line 158](../../src/pkg/modbus/message.go#L158)) panics when the header's length is 1, so the
  data is empty.
- `response.Data[1]` ([line 160](../../src/pkg/modbus/message.go#L160)) panics when the first byte has the exception bit
  set and no exception code follows it.

Neither the transaction ID nor `ValidateResponse` is checked first. `ReadCoils.ValidateResponse` does check the data
length, but it runs after `checkForException`. Also, a header with a length of 0 wraps `Length - 1` round to 65535.
`ReadResponse` then waits for 64 KiB that never comes, until the 5-second reply timeout.

A throwaway test sent `Send` both replies from a stub device (`00 01 00 00 00 01 01` and `00 01 00 00 00 02 01 81`).
It got `index out of range [0] with length 0` and `index out of range [1] with length 1`. In the server, net/http
recovers the panic, so the caller gets a dropped connection instead of an error, and a program stops wherever it was.
The CLI crashes outright. A well-behaved device never sends these replies, but a faulty device, or anything else
listening on the address, can.

## Fix

- In `ReadResponse`, reject a header whose length is under 2 (the unit ID plus at least a function code) and whose
  protocol ID isn't 0, before allocating anything.
- In `checkForException`, return an error when the data is empty, or when it's an exception reply shorter than 2 bytes.

## Check

Table tests in `pkg/modbus` that send those replies from `startSilentDevice`: a length of 0, a length of 1, a lone
exception byte and a non-zero protocol ID. `Send` returns an error for each, with no panic.

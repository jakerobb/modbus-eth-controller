# Reject out-of-range relay numbers

A program can name any relay number, and nothing checks it. [`ParseProgram`](../../src/pkg/api/program.go#L65-L75)
only requires `address`. [`Command.RelayIndex`](../../src/pkg/api/command.go#L22-L24) subtracts 1, and
[`NewWriteSingleCoil`](../../src/pkg/modbus/write-single-coil.go#L25-L31) casts the result to `uint16`, so a number
outside 1 to 65536 wraps around to some other coil address and is sent to the device. The data bytes of the Write
Single Coil request for an `on` command:

```text
relay 0      ->  05 ff ff ff 00   (coil 0xFFFF)
relay -3     ->  05 ff fc ff 00   (coil 0xFFFC)
relay 256    ->  05 00 ff ff 00   (coil 0x00FF)
relay 65537  ->  05 00 00 ff 00   (coil 0, which is relay 1)
```

Relay 256 matters most on the Waveshare boards this is built for: their documentation uses address `0x00FF` to switch
every relay at once. So a typo can switch every relay on, or switch the wrong one, when it should be rejected.

The README makes this easy to hit. It says "Relay numbers are one-indexed (e.g. 1-8)"
([README.md line 130](../../README.md#L130)), but its "chasing" example a few lines later
([lines 146-153](../../README.md#L146-L153)) uses relays 0 to 7. Copied as is, its first command writes coil `0xFFFF`
and every other command drives the relay one below the one intended. (The real
[`christmas.json`](../../sample-programs/christmas.json) uses 1 to 8.)

An unknown `command` is also caught only when it's reached
([`BuildMessage`](../../src/pkg/api/command.go#L35-L36), called from `Program.Run`), after the commands before it have
already switched relays. That leaves the board half-way through the program.

## Fix

Validate every command when a program is parsed, in `ParseProgram`, so the server answers `/run` with a 400 and the
CLI fails before anything is sent: `relay` from 1 to 65536, and `command` one of `on`, `off` and `toggle`. Name the
group and command in the error, as `Run`'s errors do. Programs on disk go through the same function, so a bad stored
program fails to load instead of failing halfway through a run.

Fix the README's chasing example to use relays 1 to 8, matching `christmas.json`.

## Check

A test of `ParseProgram` rejects relays 0, -1 and 65537 and an unknown command, and accepts 1 and 65536. A `POST /run`
with `{"command": "on", "relay": 0}` returns 400 without opening a connection to the device. The README example uses
1 to 8.

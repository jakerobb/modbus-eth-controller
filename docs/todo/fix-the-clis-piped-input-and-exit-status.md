# Fix the CLI's piped input and exit status

The one-off CLI mode ([`src/cmd/main.go`](../../src/cmd/main.go)) has three problems, all in how it reads programs and
reports the result.

**Piped input is ignored on Linux.** [`readInputPrograms`](../../src/cmd/main.go#L80-L81) reads stdin only when
`info.Size() > 0`. For a redirected file that's the file's size, but on Linux a pipe always reports size 0, so
`cat prog.json | modbus-eth-controller` (or anything else that pipes, including `docker run -i`) never reads the
program: it prints the usage and exits 1. macOS reports the bytes waiting in a pipe, which is why it works there.
Built for linux/arm64 and run on a Debian host, with `not json` as the input:

```text
echo "not json" | ./modbus-eth-controller   ->  Usage: ...                       (stdin ignored)
./modbus-eth-controller < file              ->  "Failed to parse program from stdin"
```

**The exit status reflects only the last program.** [`main`](../../src/cmd/main.go#L54-L67) overwrites `err` on each
program and exits 1 only if the last one failed. A missing file is logged and skipped
([lines 97-99](../../src/cmd/main.go#L97-L99)) and doesn't count at all. With one program pointing at a closed port and
one that succeeds:

```text
modbus-eth-controller bad.json good.json      ->  exit 0
modbus-eth-controller good.json bad.json      ->  exit 1
modbus-eth-controller missing.json good.json  ->  exit 0
```

So a script or automation calling the CLI can't tell that a program failed.

**The README's Docker example runs the server.** The [README](../../README.md#one-off-execution-reads-program-from-stdin-or-file)
gives `docker run --rm -v ... jakerobb/modbus-eth-controller:latest < my-program.json` for one-off execution, but the
[Dockerfile](../../Dockerfile)'s `ENTRYPOINT` is `["/modbus-eth-controller", "--server"]`, so the container always
starts in server mode (arguments are appended after `--server`, which `main` checks first). Without `-i`, `docker run`
doesn't pass stdin to the container either.

## Fix

- Read stdin whenever it isn't a terminal (`info.Mode()&os.ModeCharDevice == 0`), dropping the size check. An empty
  read then just means no program from stdin.
- Track failure across the whole run: any program that fails to read, parse or run makes the exit status non-zero.
  Decide whether a missing file should stop the run before anything executes (as a parse error already does) or only
  fail the exit status; stopping first is safer for relays.
- Fix the README example: either move `--server` from `ENTRYPOINT` to `CMD`, so arguments replace it, or document
  `docker run -i --rm --entrypoint /modbus-eth-controller ...`. Moving it to `CMD` keeps the server as the default:
  the homelab Deployment (`manifests/modbus-controller/` in the homelab repo) sets no `args`, so it would still start
  with `--server`.

## Check

On Linux, `echo '<program>' | modbus-eth-controller` runs the program; `modbus-eth-controller bad.json good.json` and
`modbus-eth-controller missing.json good.json` exit non-zero; and the README's Docker command runs a program rather
than starting the server.

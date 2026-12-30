# Contributing to PrintBridge

Thanks for helping make printing on Linux simple, private and ad-free.

## Ways to help

- **Test on a real printer** and report the result in an issue: printer
  model, connection type (IPP, AirPrint or CUPS), and what worked.
- **Report bugs** with the printer model, your Linux distribution, the
  file type, and the exact error message PrintBridge showed.
- **Improve documentation** so a first-time user can succeed without help.
- **Write Go code**: fix a bug, add a test, or implement a discussed feature.

## Development

PrintBridge is a Go program with the web interface embedded in one binary.

```sh
go vet ./...
go test ./...
go build -o printbridge .
./printbridge
```

Open the address it prints. Use a separate config directory while testing:

```sh
XDG_CONFIG_HOME=/tmp/printbridge-test ./printbridge --port 18787
```

## Pull requests

1. Open an issue first for larger changes so the approach can be agreed.
2. Keep each pull request to one logical change.
3. Add or update tests for behaviour you change.
4. Run `gofmt`, `go vet ./...` and `go test ./...` before opening it.
5. Describe what you tested, including the printer model if relevant.

## Design rules

- No ads, no account, no telemetry, no cloud upload.
- Graphical setup and use; no terminal in the normal path.
- Lightweight: small binary, low memory, few dependencies.
- Honest interface: never offer a setting the printer cannot perform.
- Plain English errors that say what to do next.

## Licence

By contributing, you agree that your contribution is licensed under
MIT OR Apache-2.0, the same terms as the project.

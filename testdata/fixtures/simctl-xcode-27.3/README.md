# simctl capture (Xcode 27.3, build 27C47)

`xcrun simctl list devices -j` on darwin-arm64 with one simulator booted. Only five devices are
kept, and the home directory is `/Users/me`.

What it shows: `devices` maps a runtime identifier to its devices, each with `udid`, `name` and
`state` (`Booted`, `Shutdown`); a runtime with no device kept is an empty list.

| file | read by |
|---|---|
| `list-devices.json` | `internal/server/slots_internal_test.go`: which simulators run |

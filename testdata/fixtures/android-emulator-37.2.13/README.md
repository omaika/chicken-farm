# Android emulator 37.2.13 capture (process list)

`ps -A -o pid=,ppid=,command=` on darwin-arm64 while one emulator ran, started as
`emulator -avd dupless_api30 -no-window -no-audio -no-boot-anim -read-only -no-snapshot` (Android
emulator 37.2.13, build 16740729). Only the lines of the emulator's processes and one unrelated line
are kept, and the home directory is `/Users/me`.

What it shows: the `emulator` launcher replaces itself with `qemu-system-<arch>[-headless]` under the
same pid, which carries `-avd <name>`; `crashpad_handler` and `netsimd` run beside it. A SIGTERM to
that pid ended the emulator and both helpers within a second (with `-no-snapshot`; without it, the
emulator saves its quick-boot snapshot first).

| file | read by |
|---|---|
| `ps.txt` | `internal/server/devices_test.go`: which lines are emulators, and their AVD names |

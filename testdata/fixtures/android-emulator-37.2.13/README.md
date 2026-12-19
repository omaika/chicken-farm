# Android emulator 37.2.13 capture (process list)

`ps -A -o pid=,ppid=,command=` on darwin-arm64 while one emulator ran, started as
`emulator -avd dupless_api30 -no-window -no-audio -no-boot-anim -read-only -no-snapshot` (Android
emulator 37.2.13, build 16740729). Only the lines of the emulator's processes and one unrelated line
are kept, and the home directory is `/Users/me`.

What it shows: the `emulator` launcher replaces itself with `qemu-system-<arch>[-headless]` under the
same pid, which carries `-avd <name>`; `crashpad_handler` and `netsimd` run beside it. A SIGTERM to
that pid ended the emulator and both helpers within a second (with `-no-snapshot`; without it, the
emulator saves its quick-boot snapshot first).

`ps-env.txt` is `ps -A -E -ww -o pid=,ppid=,command=` on the same machine, with the environment
after each command. The emulator was launched detached, as `flutter emulators --launch` does:
`( env -i HOME=$HOME PATH=/usr/bin:/bin PIGGERY_SLOT_PID=4242 nohup emulator -avd dupless_api30
-no-window -no-audio -no-boot-anim -read-only -no-snapshot & )`. Its launcher's parent was gone at
once (ppid 1), and `qemu-system-*` still had `PIGGERY_SLOT_PID=4242`, as its helpers did. The
launcher adds variables of its own; a value can hold a space (`MESA_RGB_VISUAL=TrueColor 24`).

| file | read by |
|---|---|
| `ps.txt` | `internal/server/slots_internal_test.go`: which lines are emulators, and their AVD names |
| `ps-env.txt` | `internal/server/slots_internal_test.go`: the slot run named in an emulator's environment |

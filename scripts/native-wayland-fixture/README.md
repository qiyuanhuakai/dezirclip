# Private Wayland acceptance tests

Build [dzc-dev and the matching desktop](../../docs/ci.md) first. Use an unprivileged Linux user with bubblewrap, user namespaces and the [desktop test dependencies](../ci/linux-dependencies.sh). The Go driver mounts the checked binaries and synthetic data in a private compositor with its own home, bus and clipboard. Do not point the Rust fixtures directly at a user's graphical session.

```sh
bin="$PWD/artifacts/dzc-desktop/x86_64-unknown-linux-gnu"
dist/dzc-dev test desktop --list
dist/dzc-dev test desktop --desktop-dir "$bin" \
  --scenario wayland-platform,wayland-history,wayland-items \
  --report "$PWD/dist/wayland-report.json"
```

`wayland-platform` builds the [negative protocol server](../../tests/fixtures/wayland-negative.c) using the staging ext-data-control XML. The [driver](../../tools/internal/acceptance/wayland_linux.go) checks its inputs and owns cleanup. Use the [CI scenario list](../ci/desktop.sh) for full Sway coverage, including drag, settings, privacy, screenshots and recovery. The report distinguishes omitted cases, unavailable prerequisites and failures.

Run `gnome-service` and `gnome-desktop` separately in the [GNOME fixture](../tests/gnome-clipboard.sh). Use `DZC_GNOME_TEST_IMAGE` for an isolated image with the matching Shell and Mutter. The extension runs in GJS. The separate `kwin-desktop` scenario needs `DZC_KWIN_TEST_IMAGE` and the [KWin fixture](../../tests/fixtures/kwin.Dockerfile). Record compositor and protocol versions with results. Headless tests do not establish every physical desktop's portal permissions. See [session limitations](../../docs/wayland-experimental.md).

# Windows installer qualification

Release runs the [native Windows driver](../tools/internal/acceptance/installer_windows.go) separately on x64 and ARM64. It validates predecessor signatures and compares the installed tree with the staged files. It exercises each [pinned predecessor](../tools/internal/upgrade/checkpoints.go) independently (0.3.3 Native, 0.4.4 and RC.4 for the 0.5.0 release), then checks clean installation, update hand-off, locked files, repair, uninstall, retained user files and reinstall. [Package fixtures](../tools/internal/acceptance/packages.go) use isolated synthetic profiles. An archive inspection or a successful build alone proves none of these runtime checks.

Follow [CI and release](ci.md) for the tag, original run and attempt inputs. An invocation without those inputs replays the historical Native pair only. A previous receipt cannot qualify another candidate. See [data safety](data-safety.md) before restoring a user profile.

For the former dual-edition workflow see the [archived test plan](https://github.com/qiyuanhuakai/dezirclip/blob/v0.4.4/docs/release-windows-upgrade.md) and the [retired workflow](https://github.com/qiyuanhuakai/dezirclip/blob/7cd1d8fcac516b62fea3e9b07fe2c5c10fb0ac0a/.github/workflows/release-windows-upgrade.yml).

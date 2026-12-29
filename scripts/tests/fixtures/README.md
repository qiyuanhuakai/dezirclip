# Native acceptance fixtures

- `history-consumer` exercises the public Go client in isolated modules with and without a canvas.
- `mygo-linux` targets placement and focus in a temporary copy of the pinned module.
- `windows-quick-panel.rs` is built only into the Windows acceptance example.
- `x11-paste-target.c` owns an isolated selection and verifies actual Ctrl+V delivery of UTF-8 and CRLF.
- The English and Simplified Chinese OCR samples contain synthetic text. Their former Flatpak harness remains archived at [v0.4.4](https://github.com/qiyuanhuakai/dezirclip/tree/v0.4.4/scripts/tests/fixtures).

The drivers use the private profiles described in [the verification inventory](../../../docs/verification-v0.5.md).

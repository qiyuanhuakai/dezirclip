# Release identity receipts

Use the [release workflow](../.github/workflows/release.yml) and the [CI guide](ci.md). The [release verifier](../tools/internal/release/verify.go) checks the product archive set against its tag, revision and platform. The [evidence reader](../tools/internal/release/evidence.go) binds receipts to the original run, job and artifact. A rerun selects the latest execution of each required job as of the requested attempt. Missing or conflicting originals stop publication.

The normal Native edition has 32 product files plus `dezirclip-candidate.json`. The Windows ZIP archives contain the standalone CLI. A CLI binary from those archives cannot replace a desktop sidecar. Platform signatures cover ten desktop updater assets. Checksums, installer transaction tests, update signatures and Apple code signing answer separate questions.

For the previous desktop combinations and receipt formats see the [archived collector notes](https://github.com/qiyuanhuakai/dezirclip/blob/v0.4.4/docs/release-identities.md) and the [retired workflow](https://github.com/qiyuanhuakai/dezirclip/blob/7cd1d8fcac516b62fea3e9b07fe2c5c10fb0ac0a/.github/workflows/release-identities.yml).

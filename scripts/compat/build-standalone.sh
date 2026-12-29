#!/usr/bin/env bash
set -euo pipefail
mkdir -p /work/project /work/home
if [ -d /registry-seed ] && [ ! -d /cargo/registry/index ]; then
    mkdir -p /cargo/registry
    cp -a /registry-seed/. /cargo/registry/
fi
tar -C /source --exclude=target --exclude='crates/*/target' -cf - \
    --verbatim-files-from --files-from=/source/crates/dzc-protocol/standalone-inputs.txt \
    | tar -C /work/project -xf -
cd /work/project
common=(--release --locked --no-default-features --target "$DZC_BUILD_TARGET")
cargo build -p dzc-cli --bin dzc "${common[@]}"
if [ "$DZC_CLI_PACKAGE_ONLY" = true ]; then
    exit 0
fi
binary="/target/$DZC_BUILD_TARGET/release/dzc"
before="$(sha256sum "$binary")"
cargo check -p dzc-cli --lib --bin dzc "${common[@]}"
cargo test -p dzc-cli --lib --bin dzc "${common[@]}"
cargo test -p dzc-core -p dzc-platform -p dzc-protocol --lib "${common[@]}"
test "$before" = "$(sha256sum "$binary")"

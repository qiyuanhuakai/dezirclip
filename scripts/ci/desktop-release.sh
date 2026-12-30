#!/usr/bin/env bash
# Compile and pack before any updater credential is present. Every operation
# after packaging works on the exact bytes produced here.
set -euo pipefail
packages="$RUNNER_TEMP/desktop-candidate"
case "$1" in
  linux)
    bash scripts/compat/build-appimage.sh helpers
    dist/dzc-dev build --target "$DZC_TARGET" --use-helpers
    dist/dzc-dev appimage sdk --target "$DZC_PLATFORM" --out "$DZC_GTK_SDK"
    dist/dzc-dev package desktop --target "$DZC_PLATFORM" --revision "$GITHUB_SHA" \
      --out "$packages" --layer-shell "$DZC_GTK_SDK/layer-shell"
    if [[ $DZC_PLATFORM == linux-x86_64 ]]; then
      [[ $DZC_ARCH_BUILDER_IMAGE =~ ^archlinux:base-devel@sha256:[0-9a-f]{64}$ ]]
      version=$(dist/dzc-dev version check | jq -er '.Version')
      install -d "$RUNNER_TEMP/arch-release"
      docker run --rm --network none --user "$(id -u):$(id -g)" \
        -v "$GITHUB_WORKSPACE/dist/dzc-dev:/dzc-dev:ro" \
        -v "$GITHUB_WORKSPACE/scripts/bundle-archlinux.sh:/bundle.sh:ro" \
        -v "$packages:/mygo:ro" -v "$RUNNER_TEMP/arch-release:/output" \
        "$DZC_ARCH_BUILDER_IMAGE" /dzc-dev guard run bash /bundle.sh "v$version" \
        "/mygo/DezirClip-MyGo_${version}_amd64.deb" /output
      cp "$RUNNER_TEMP/arch-release/"*.pkg.tar.zst "$RUNNER_TEMP/arch-release/"*.src.tar.gz "$packages/"
    fi
    ;;
  sign)
    flags=()
    if [[ $GITHUB_EVENT_NAME == push ]]; then
      [[ $GITHUB_REF_TYPE == tag ]]
    else
      [[ $DZC_RELEASE_MODE == verify-release-builds ]]
      flags=(--rehearsal-public-key "$RUNNER_TEMP/rehearsal.pub")
    fi
    if [[ $RUNNER_OS == Linux ]]; then
      files=("$packages/"*.AppImage "$packages/"*.deb "$packages/"*.rpm)
    else
      files=("$packages/"*.exe)
    fi
    dist/dzc-dev release sign "${flags[@]}" "${files[@]}"
    ;;
  stage)
    if [[ $RUNNER_OS == Linux ]]; then
      docker build --target smoke -t dzc-appimage:smoke -f scripts/compat/appimage-jammy.Dockerfile scripts
      docker run --rm --network=none --cap-drop ALL -v "$packages:/packages:ro" \
        -v "$PWD/dist/dzc-dev:/dzc-dev:ro" --entrypoint /dzc-dev dzc-appimage:smoke guard run bash /test-appimages.sh
    fi
    flags=(--tag "$GITHUB_REF_NAME")
    if [[ $GITHUB_EVENT_NAME != push ]]; then
      flags=(--rehearsal --public-key "$RUNNER_TEMP/rehearsal.pub")
    fi
    dist/dzc-dev release stage --kind desktop --target "$DZC_PLATFORM" --dir "$packages" "${flags[@]}"
    ;;
  *) exit 2 ;;
esac

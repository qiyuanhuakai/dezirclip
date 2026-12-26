# syntax=docker/dockerfile:1
# Jammy has the Vulkan SDK but not glslc. Only the build tool (never its
# libraries or its sysroot) crosses from Bookworm into the build stage.
FROM debian:bookworm-slim@sha256:88200866dfff7ea7f5cbcb6ec7c8a701889efe6fe859fe64d6990e4b07ea4171 AS shaders
RUN apt-get -o Acquire::Retries=3 update -qq \
    && apt-get -o Acquire::Retries=3 install -y --no-install-recommends glslc \
    && mkdir /shaderc && cp -L /usr/bin/glslc /usr/lib/*/libshaderc.so.1 /shaderc/

FROM ubuntu:22.04@sha256:0a9887931b0e38af2e3487ed39e29436b0535c4f3f52e57745baaf79d1898956 AS jammy
ARG DEBIAN_FRONTEND=noninteractive
RUN printf '%s\n' 'Acquire::Retries "3";' 'Acquire::http::Timeout "30";' \
    'Acquire::https::Timeout "30";' 'APT::Update::Error-Mode "any";' > /etc/apt/apt.conf.d/80dzc

# Keep the smoke image independent of the SDK. No WebKit, newer GTK or build
# tree is mounted when the signed packages are actually opened offline.
FROM jammy AS smoke
RUN apt-get update -qq && apt-get install -y --no-install-recommends \
    binutils file dbus-x11 xvfb xauth openbox xdotool x11-utils fonts-dejavu-core \
    libgtk-3-0 libgtk-4-1 libgl1 libegl1 libgles2 libgl1-mesa-dri libxtst6 \
    libxi6 libxrandr2 libasound2 libnss3 libxkbcommon-x11-0 at-spi2-core \
    && rm -rf /var/lib/apt/lists/*
COPY compat/test-appimages.sh /test-appimages.sh
USER nobody
ENTRYPOINT ["bash", "/test-appimages.sh"]

FROM jammy AS builder
ARG REFRESH
RUN echo "Ubuntu package refresh: $REFRESH" && apt-get update -qq \
    && apt-get install -y --no-install-recommends \
    build-essential ca-certificates curl file git clang libclang-dev libssl-dev \
    pkg-config python3 python3-setuptools python3-packaging ninja-build gettext \
    libwebkit2gtk-4.1-dev libayatana-appindicator3-dev libgtk-layer-shell0 \
    librsvg2-dev patchelf libpipewire-0.3-dev libgbm-dev libx11-dev libxi-dev \
    libxrandr-dev libxtst-dev libdbus-1-dev xdg-utils squashfs-tools desktop-file-utils \
    libgtk-4-dev libexpat1-dev libffi-dev libxml2-dev libpcre2-dev libmount-dev \
    libxinerama-dev libdrm-dev libvulkan-dev sassc xz-utils wget
COPY --from=shaders /shaderc/ /opt/shaderc/
RUN printf '%s\n' '#!/bin/sh' 'LD_LIBRARY_PATH=/opt/shaderc exec /opt/shaderc/glslc "$@"' \
    > /usr/local/bin/glslc && chmod +x /usr/local/bin/glslc && glslc --version
COPY compat/build-appimage-gtk.sh build-mygo-gtk4-layer-shell.sh /tmp/
RUN bash /tmp/build-appimage-gtk.sh && rm -rf /var/lib/apt/lists/*

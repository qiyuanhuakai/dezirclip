# syntax=docker/dockerfile:1
FROM ubuntu:22.04@sha256:0a9887931b0e38af2e3487ed39e29436b0535c4f3f52e57745baaf79d1898956 AS jammy
ARG DEBIAN_FRONTEND=noninteractive
RUN printf '%s\n' 'Acquire::Retries "3";' 'Acquire::http::Timeout "30";' \
    'Acquire::https::Timeout "30";' 'APT::Update::Error-Mode "any";' > /etc/apt/apt.conf.d/80dzc

# Keep the smoke image independent of the SDK. No WebKit, newer GTK or build
# tree is mounted when the signed packages are actually opened offline.
FROM jammy AS smoke
RUN apt-get update -qq && apt-get install -y --no-install-recommends \
    binutils file dbus-x11 xvfb xauth openbox xdotool x11-utils fonts-dejavu-core \
    libgtk-4-1 libgl1 libegl1 libgles2 libgl1-mesa-dri libxtst6 \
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
    pkg-config libxkbcommon-dev libxkbcommon-x11-dev libpipewire-0.3-dev \
    libgbm-dev libx11-dev libxi-dev libxrandr-dev libxtst-dev libdbus-1-dev \
    squashfs-tools desktop-file-utils libgtk-4-dev libdrm-dev libvulkan-dev xz-utils
COPY compat/pipewire-headers.sh /tmp/
RUN bash /tmp/pipewire-headers.sh && rm -rf /var/lib/apt/lists/*

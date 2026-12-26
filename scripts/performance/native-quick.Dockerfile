# Synthetic desktop only. The two measurements are separate offline containers.
FROM ubuntu:22.04@sha256:0a9887931b0e38af2e3487ed39e29436b0535c4f3f52e57745baaf79d1898956
ARG DEBIAN_FRONTEND=noninteractive
RUN apt-get -o Acquire::Retries=3 -o APT::Update::Error-Mode=any update -qq \
    && apt-get -o Acquire::Retries=3 install -y --no-install-recommends \
    dbus-x11 xvfb xauth openbox xdotool x11-utils fonts-dejavu-core \
    libgtk-4-1 libgl1 libegl1 libgles2 libgl1-mesa-dri libxtst6 libxkbcommon-x11-0 \
    libxi6 libxrandr2 libasound2 libnss3 at-spi2-core gir1.2-atspi-2.0 gir1.2-gtk-3.0 \
    python3 python3-gi python3-pil \
    && rm -rf /var/lib/apt/lists/*
WORKDIR /tmp
USER nobody
ENV LANG=C.UTF-8 HOME=/tmp/home GDK_BACKEND=x11 XDG_SESSION_TYPE=x11 GTK_A11Y=atspi \
    NO_AT_BRIDGE=0 LIBGL_ALWAYS_SOFTWARE=1 MYGO_GPU=0 PYTHONDONTWRITEBYTECODE=1

FROM debian:trixie-slim
COPY dzc-apt-ca.pem apt-runtime-repositories.sh /run/
SHELL ["/bin/bash", "-ec"]
RUN . /run/apt-runtime-repositories.sh && install_runtime_apt_packages kwin-wayland wl-clipboard dbus-daemon libgtk-4-1 libgtk-3-0t64 libgtk4-layer-shell0 libgstreamer1.0-0 gstreamer1.0-plugins-base gstreamer1.0-plugins-good libx11-6 libxi6 libxrandr2 libxtst6 libdbus-1-3 xdg-utils fonts-dejavu-core libgl1-mesa-dri mesa-vulkan-drivers at-spi2-core
RUN useradd --create-home --home-dir /home/fixture fixture && mkdir /fixture && chown fixture /fixture && dbus-uuidgen --ensure=/etc/machine-id
USER fixture
WORKDIR /fixture

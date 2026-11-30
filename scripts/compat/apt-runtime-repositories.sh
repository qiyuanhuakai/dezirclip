# Minimal Ubuntu and Debian images do not include a CA bundle. The runner's
# trusted bundle is supplied at /run/dzc-apt-ca.pem.
install_runtime_apt_packages() {
    local options=(
        -o Acquire::https::CaInfo=/run/dzc-apt-ca.pem
        -o Acquire::https::Timeout=12
        -o Acquire::Retries=1
    )
    local source
    for source in /etc/apt/sources.list /etc/apt/sources.list.d/*.sources /etc/apt/sources.list.d/*.list; do
        if [ -f "$source" ]; then
            # The Ubuntu archive serves the security suite with the same
            # signed metadata as the separately hosted security endpoint.
            sed -i -e 's|http://|https://|g' \
                -e 's|https://security\.ubuntu\.com/ubuntu/|https://archive.ubuntu.com/ubuntu/|g' "$source"
        fi
    done
    apt-get "${options[@]}" -o APT::Update::Error-Mode=any update -qq &&
        DEBIAN_FRONTEND=noninteractive apt-get "${options[@]}" install -y --no-install-recommends "$@"
}

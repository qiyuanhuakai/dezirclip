#!/usr/bin/env bash
# Usage: bash scripts/performance/native-quick.sh OLD.AppImage NEW.AppImage
# Only these two binaries, the four checked-in probes and the synthetic seed
# enter containers. No host mounts, host services, network or user profile.
set -euo pipefail
if [[ $# != 2 || ! -s $1 || ! -s $2 ]]; then
    echo "Usage: $0 OLD.AppImage NEW.AppImage" >&2
    exit 2
fi
old=$(realpath -- "$1")
new=$(realpath -- "$2")
cd "$(dirname "$0")/.."
image=${DZC_QUICK_IMAGE:-}
if [[ -z "$image" ]]; then
    digest=$(sha256sum performance/native-quick.Dockerfile | cut -c1-16)
    image=dezirclip-native-quick:$digest
    if ! docker image inspect "$image" >/dev/null 2>&1; then
        start=$SECONDS
        docker build -t "$image" - <performance/native-quick.Dockerfile
        echo "Prepared desktop image in $((SECONDS-start)) s (outside measurement)"
    fi
fi
image=$(docker image inspect --format '{{.Id}}' "$image")
echo "Desktop $image, 2 CPUs, 2 GiB, no network, Xvfb 1280x900, software, FlatWhite light"
sha256sum -- "$old" "$new"
scratch=$(mktemp -d)
trap 'rm -f -- "$scratch"/{seed.tar,old.log,new.log,image.AppImage} && rmdir -- "$scratch"' EXIT
probes=(tests/mygo-desktop-x11.py tests/mygo-history-performance-x11.py tests/mygo_x11_input.py tests/x11_input.py)
limits=(--rm --init --cap-drop ALL --security-opt no-new-privileges --network none --cpus 2 --memory 2g --memory-swap 2g)
deadline=$((SECONDS+300))
run() {
    local what=$1 app=$2 remaining=$((deadline-SECONDS))
    if (( remaining <= 0 )); then echo "Time budget exhausted" >&2; return 124; fi
    install -m 700 -- "$app" "$scratch/image.AppImage"
    local files=(-C "$scratch" image.AppImage)
    if [[ $what != prepare ]]; then files+=(seed.tar); fi
    tar -cf - "${probes[@]}" "${files[@]}" | timeout -k 3 "$remaining" \
        docker run "${limits[@]}" -i "$image" bash -euc '
        umask 077
        tar --no-same-owner -xf -
        ./image.AppImage --appimage-extract >/dev/null
        desktop="$PWD/squashfs-root/usr/lib/DezirClip-MyGo/dzc-desktop"
        test -x "$desktop"
        export XDG_RUNTIME_DIR="$HOME/runtime" XDG_DATA_HOME="$HOME/data" XDG_CONFIG_HOME="$HOME/config"
        export XDG_CACHE_HOME="$HOME/cache" DEZIRCLIP_DB_PATH="$HOME/data/clipboard.db"
        export XDG_DATA_DIRS="$PWD/squashfs-root/usr/share:/usr/local/share:/usr/share" PYTHONPATH="$PWD/tests"
        mkdir -m700 -p "$HOME"/{runtime,data,config,cache}
        if [[ "$1" == prepare ]]; then
            python3 -c "import runpy,sys,pathlib;runpy.run_path(\"tests/mygo-history-performance-x11.py\")[\"prepare_quick\"](pathlib.Path(sys.argv[1]),pathlib.Path.home())" "$desktop" >&2
            tar -C "$HOME" -cf - data
        else
            tar -C "$HOME" --no-same-owner -xf seed.tar
            exec xvfb-run -a -s "-screen 0 1280x900x24 -nolisten tcp" dbus-run-session -- \
                python3 tests/mygo-desktop-x11.py "$desktop" "$HOME" --native-quick
        fi
    ' -- "$what"
}
run prepare "$old" >"$scratch/seed.tar"
for label in old new; do
    if ! run "$label" "${!label}" >"$scratch/$label.log" 2>&1; then
        tail -25 "$scratch/$label.log" >&2
        echo "$label failed or exceeded five minutes. No samples were replaced." >&2
        exit 1
    fi
    grep '^native_quick ' "$scratch/$label.log"
done
tar -cf - "${probes[@]}" -C "$scratch" old.log new.log | docker run "${limits[@]}" -i "$image" bash -euc '
    tar --no-same-owner -xf -
    PYTHONPATH=tests python3 -c "import runpy,pathlib;runpy.run_path(\"tests/mygo-history-performance-x11.py\")[\"quick_report\"](pathlib.Path(\"old.log\"),pathlib.Path(\"new.log\"))"
'
echo "Elapsed $((SECONDS+300-deadline)) s including seed and container startup"

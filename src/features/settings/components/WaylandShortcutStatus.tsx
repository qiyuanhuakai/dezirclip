import { useSyncExternalStore } from "react";
import { getCurrentWindow } from "@tauri-apps/api/window";
import { invoke } from "../../../shared/lib/desktopInvoke";
import { normalizeShortcutForCompare as normalize } from "../../../shared/lib/shortcutKeys";

type Bindings = Record<string, string>;
const listeners = new Set<() => void>();
let assigned: Bindings | null = null;
let disconnect: (() => void) | undefined;

// One listener for all open editors. Subscribe before the snapshot, since the
// user can confirm or change the bindings while the settings window opens.
function connect() {
    let active = true;
    let updated = false;
    const publish = (value: Bindings) => {
        if (!active) return;
        assigned = value;
        listeners.forEach(listener => listener());
    };
    const subscription = getCurrentWindow().listen<Bindings>("wayland-shortcuts-changed", event => {
        updated = true;
        publish(event.payload);
    });
    void subscription.then(async () => {
        if (!active) return;
        const initial = await invoke<Bindings>("wayland_shortcut_bindings");
        if (!updated) publish(initial);
    }).catch(() => { if (!updated) publish({}); });
    return () => {
        active = false;
        assigned = null;
        void subscription.then(unlisten => unlisten()).catch(() => {});
    };
}

function subscribe(listener: () => void) {
    listeners.add(listener);
    if (listeners.size === 1) disconnect = connect();
    return () => {
        listeners.delete(listener);
        if (listeners.size === 0) {
            disconnect?.();
            disconnect = undefined;
        }
    };
}

export function WaylandShortcutStatus({ t, chords }: {
    t: (key: string) => string;
    chords: readonly string[];
}) {
    const report = useSyncExternalStore(subscribe, () => assigned);
    if (!report) return null;
    const messages = chords.flatMap(chord => {
        if (!chord || /^(MouseMiddle|MButton)$/i.test(chord.trim())) return [];
        const actual = Object.entries(report).find(([key]) => normalize(key) === normalize(chord))?.[1];
        if (actual && normalize(actual) === normalize(chord)) return [];
        return [t(actual ? "wayland_shortcut_assigned" : "wayland_shortcut_unconfirmed")
            .replace("{key}", () => chord).replace("{actual}", () => actual ?? "")];
    });
    return messages.length ? <p role="status" className="settings-description">{messages.join(" ")}</p> : null;
}

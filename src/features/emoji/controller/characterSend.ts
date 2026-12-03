type Character = { readonly content: string; readonly contentType: string };
type Access = { readonly epoch: number; readonly hostInstanceId: string; isCurrent(): boolean };
type Destination = { readonly manualCopy: boolean; readonly foregroundClipboard: boolean };

interface CharacterEffects {
    capture(): Access | null;
    foregroundCopy(character: Character, access: Access): Promise<void>;
    transfer(character: Character, access: Access, paste: boolean): Promise<unknown>;
}

type Notice = "idle" | "wayland_manual_copy_done" | "native_emoji_send_failed";

export function createCharacterSend() {
    let notice: Notice = "idle";
    let presentation = 0;
    let latest = 0;
    let tail = Promise.resolve();
    const listeners = new Set<() => void>();
    const show = (next: Notice) => {
        if (notice === next) return;
        notice = next;
        listeners.forEach(listener => listener());
    };

    return {
        getSnapshot: () => notice,
        subscribe(listener: () => void) {
            listeners.add(listener);
            return () => { listeners.delete(listener); };
        },
        send(character: Character, destination: Destination, effects: CharacterEffects): Promise<void> {
            const owner = presentation;
            const ticket = ++latest;
            const access = effects.capture();
            if (!access) {
                show("native_emoji_send_failed");
                return Promise.resolve();
            }
            show("idle");
            const current = () => owner === presentation && access.isCurrent();
            const report = (result: Notice) => {
                if (ticket === latest && current()) show(result);
            };
            const work = tail.then(async () => {
                if (!current()) return;
                try {
                    if (destination.foregroundClipboard) await effects.foregroundCopy(character, access);
                    else await effects.transfer(character, access, !destination.manualCopy);
                    if (destination.manualCopy) report("wayland_manual_copy_done");
                } catch {
                    report("native_emoji_send_failed");
                }
            });
            tail = work;
            return work;
        },
        retire() {
            presentation++;
            show("idle");
        },
    };
}

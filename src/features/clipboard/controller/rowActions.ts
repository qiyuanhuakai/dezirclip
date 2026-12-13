import type { ClipboardEntry } from "../../../shared/types";
import { isSensitiveEntry } from "../../../shared/lib/privacyRuntime";

type Action = { type: "transform"; kind: string } | { type: "image" | "share" };
type Ports = {
    item: ClipboardEntry;
    hidden: boolean;
    mygo: boolean;
    access: () => { epoch: number; isCurrent(): boolean } | null;
    current: () => boolean;
    read?: () => Promise<ClipboardEntry>;
    invoke(command: "copy_to_clipboard" | "share_history_entry" | "transform_text", params: Record<string, unknown>): Promise<unknown>;
    share?: (text: string) => Promise<void>;
    message(key: "privacy_reveal_first" | "share_in_progress" | "native_share_unavailable"): string;
    started?: (kind: string) => void;
    copied?: (kind: string) => void;
    failed?: (kind: string, message: string) => void;
};

const copy = { paste: false, deleteAfterUse: false, pasteWithFormat: false, moveToTop: false };

// A mounted row owns at most one outstanding write and one share. Losing the
// source invalidates notifications too, even after dispatch to the OS.
export function createRowActions() {
    const pending = new Set<"copy" | "share">();
    return async function run(action: Action, ports: Ports) {
        const { item, mygo, message, failed } = ports;
        if (!ports.current() || (action.type === "image" && item.content_type !== "image")) return;
        const lane = action.type === "share" ? "share" : "copy";
        if (pending.has(lane)) {
            if (lane === "share") failed?.("share", message("share_in_progress"));
            return;
        }
        const access = ports.access();
        if (!access || ports.hidden) {
            failed?.(action.type === "transform" ? action.kind : "privacy_read", message("privacy_reveal_first"));
            return;
        }
        const current = () => ports.current() && access.isCurrent();
        if (!current()) return;
        const kind = action.type === "transform" ? action.kind : action.type === "image" ? "image_base64" : "share";
        const sensitive = isSensitiveEntry(item);
        const host = { expectedHostInstanceId: item.host_instance_id, expectedPrivacyEpoch: access.epoch };
        const nativeShare = !mygo && !!item.host_instance_id && item.id !== 0;
        pending.add(lane);
        try {
            if (action.type === "image") {
                await ports.invoke("copy_to_clipboard", {
                    ...copy, content: item.content, contentType: "image", id: item.id, pasteImageAsBase64: true,
                    expectedHostInstanceId: item.host_instance_id, expectedPrivacyEpoch: sensitive ? access.epoch : undefined,
                    ...(mygo ? { viewEpoch: access.epoch } : {}),
                });
            } else {
                if (action.type === "share") {
                    if (nativeShare) {
                        // Never fall back to a second share after an uncertain Host result.
                        await ports.invoke("share_history_entry", { ...host, id: item.id, allowSensitive: sensitive });
                        return;
                    }
                    if (!ports.share || ["image", "video", "file", "files"].includes(item.content_type)) {
                        failed?.("share", message("native_share_unavailable"));
                        return;
                    }
                } else {
                    ports.started?.(kind);
                }
                if (!current()) return;
                const source = ports.read ? await ports.read() : item;
                if (!current() || source.id !== item.id || source.host_instance_id !== item.host_instance_id ||
                    source.timestamp !== item.timestamp || isSensitiveEntry(source) !== sensitive) return;
                if (action.type === "share") {
                    await ports.share?.(source.content);
                    return;
                }
                const content = await ports.invoke("transform_text", { text: source.content, kind });
                if (!current()) return;
                if (typeof content !== "string" || !content) throw new Error("transform returned empty result");
                await ports.invoke("copy_to_clipboard", {
                    ...copy, ...host, content, contentType: "text", id: 0, pasteImageAsBase64: false,
                    ...(mygo ? { derivedFromId: item.id, allowSensitive: sensitive } :
                        { derivedFromId: sensitive ? item.id : undefined, foregroundSourceId: item.id }),
                });
            }
            if (current()) ports.copied?.(kind);
        } catch (error) {
            if (!current()) return;
            if (action.type === "share") {
                if (nativeShare) { failed?.("share", message("native_share_unavailable")); return; }
                if (error instanceof Error && error.name === "AbortError") return;
            }
            failed?.(kind, error instanceof Error ? error.message : String(error));
        } finally {
            pending.delete(lane);
        }
    };
}

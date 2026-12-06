import { useEffect, useRef, useState, useSyncExternalStore } from "react";
import { DialogActions } from "@deziro/ui-react/dialog";
import { ThemeRoot, type ResolvedTheme } from "@deziro/ui-react/theme";
import { EditorDialog, scopedEditorActionClasses } from "../../../shared/components/EditorDialog";
import { confirmationActionClasses } from "../../../shared/components/confirmationActionClasses";
import { createEntryEditController, type EntryEditTarget } from "../controller/entryEdit";
import { desktopHistory } from "../../../shared/desktop/history";
import { getPrivacyEntry, invokePrivacyBound, subscribePrivacyInvalidation } from "../../../shared/lib/privacySession";
import { usePrivacySession } from "../../../shared/hooks/usePrivacySession";
import { hideCompactPreviewGlobal } from "./compactPreviewController";
import "@deziro/ui-react/styles/core.css";

interface EntryEditDialogProps {
    target: EntryEditTarget;
    t: (key: string) => string;
    onClose: () => void;
    scoped?: boolean;
    recipe?: ResolvedTheme;
}

const feedbackLabels = {
    loadFailed: "native_editor_load_failed",
    tooLarge: "native_editor_too_large",
    conflict: "native_editor_conflict",
    saveFailed: "native_editor_save_failed",
};

export default function EntryEditDialog({ target, t, onClose, scoped: inheritedScope = false, recipe }: EntryEditDialogProps) {
    const scoped = inheritedScope || recipe !== undefined;
    const privacy = usePrivacySession();
    const privateSession = privacy.phase === "ready" && privacy.snapshot?.session.active === true;
    const [editor] = useState(() => createEntryEditController({
        read: (entry, epoch, current) => entry.protected
            ? getPrivacyEntry(entry.id, entry.hostInstanceId, current)
            : invokePrivacyBound("get_privacy_entry", {
                id: entry.id, expectedHostInstanceId: entry.hostInstanceId, expectedEpoch: epoch, reveal: false,
            }),
        async digest(kind, content) {
            const bytes = new TextEncoder().encode(kind + "\0" + content);
            try {
                const digest = new Uint8Array(await crypto.subtle.digest("SHA-256", bytes));
                return Array.from(digest, byte => byte.toString(16).padStart(2, "0")).join("");
            } finally {
                bytes.fill(0);
            }
        },
        write: desktopHistory.edit,
    }));
    const state = useSyncExternalStore(editor.subscribe, editor.getSnapshot);
    const input = useRef<HTMLTextAreaElement>(null);
    const editing = state.phase === "editing" ? state : null;
    const feedback = state.phase === "failed" ? state.feedback : editing?.feedback;
    const ready = !!editing;
    useEffect(() => {
        if (!target.access.isCurrent()) { onClose(); return; }
        const stop = subscribePrivacyInvalidation(scope => {
            if (scope === "all" || target.protected) {
                editor.close();
                onClose();
            }
        });
        void hideCompactPreviewGlobal();
        void editor.load(target);
        return () => { stop(); editor.close(); };
    }, [editor, target, onClose]);
    useEffect(() => { if (ready) input.current?.focus(); }, [ready]);

    const close = () => {
        if (editing?.saving) return;
        editor.close();
        onClose();
    };

    const dialog = <EditorDialog scoped={scoped} title={t("edit_item")} closeLabel={t("common_close")} busy={!!editing?.saving} wide onClose={close} initialFocus={input}>
        <form onSubmit={event => {
            event.preventDefault();
            void editor.save(privateSession).then(saved => {
                if (!saved) return;
                onClose();
            });
        }}>
            {(state.phase === "idle" || state.phase === "loading") && <p role="status">{t("common_loading")}</p>}
            {editing && <>
                <label className="tag-manager-field" data-privacy-protected={target.protected ? "true" : undefined}
                    onDragStart={event => { if (target.protected) event.preventDefault(); }}>
                    <span>{t("input_content_placeholder")}</span>
                    <textarea ref={input} className={scoped ? undefined : "modal-textarea"} value={editing.draft} readOnly={editing.saving}
                        onChange={event => editor.setDraft(event.target.value)} spellCheck={false} />
                </label>
                {privateSession && <>
                    <label className="privacy-manual-confirm">
                        <input type="checkbox" checked={editing.confirmed} disabled={editing.saving}
                            onChange={event => editor.confirm(event.target.checked)} />
                        <span>{t("privacy_manual_edit_confirm")}</span>
                    </label>
                    <p className="privacy-manual-hint">{t("privacy_manual_edit_hint")}</p>
                </>}
            </>}
            {feedback && <p className="tag-manager-dialog-error" role="alert">{t(feedbackLabels[feedback])}</p>}
            <DialogActions cancelLabel={t("cancel")} confirmLabel={t("common_save")} onCancel={close} submit
                busy={editing?.saving} classes={scoped ? scopedEditorActionClasses : confirmationActionClasses}
                confirmDisabled={!editing || editing.feedback === "conflict" || privacy.phase !== "ready" || !editing.draft.trim() ||
                    (privateSession && !editing.confirmed)} />
        </form>
    </EditorDialog>;
    return recipe ? <ThemeRoot theme={recipe} overrides={{ fontSize: undefined }}>{dialog}</ThemeRoot> : dialog;
}

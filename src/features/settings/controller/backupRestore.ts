export interface BackupRestoreAuthority {
    readonly expectedHostInstanceId: string;
    readonly expectedEpoch: number;
    isCurrent(): boolean;
}

export interface BackupInspection {
    encrypted: boolean;
    source_sha256?: string;
    entries: Array<{ content: string }>;
}

export type BackupImportReceipt = { imported: number; skipped: number };

type Mode = "merge" | "replace";
type BackupSource = {
    path: string;
    expectedHostInstanceId: string;
    expectedEpoch: number;
    expectedSourceSha256?: string;
};
type RestoreRequest = BackupSource & { mode: Mode; passphrase?: string };
type RestoreFailure = "native_backup_picker_failed" | "native_backup_preview_failed" |
    "native_backup_import_failed" | "native_backup_source_changed";

type View = {
    mode: Mode;
    filePath: string;
    format: "json" | "encrypted" | null;
    sourceBound: boolean;
    replaceConfirmed: boolean;
    passphrase: string;
    passphraseError: boolean;
    previewEntries: readonly string[];
    failure: RestoreFailure | null;
    status: "idle" | "picking" | "importing";
};

const empty: View = {
    mode: "merge", filePath: "", format: null, sourceBound: false, replaceConfirmed: false,
    passphrase: "", passphraseError: false, previewEntries: [], failure: null, status: "idle",
};

export function createBackupRestore() {
    let view = empty;
    let sequence = 0;
    let revealEpoch = 0;
    let selected: { source: BackupSource; authority: BackupRestoreAuthority } | null = null;
    const subscribers = new Set<() => void>();

    const update = (next: Partial<View>) => {
        view = { ...view, ...next };
        subscribers.forEach(subscriber => subscriber());
    };

    const retire = () => {
        sequence += 1;
        selected = null;
        update({ ...empty, mode: view.mode });
    };

    const current = (ticket: number, authority: BackupRestoreAuthority) => {
        if (ticket !== sequence) return false;
        if (authority.isCurrent()) return true;
        retire();
        return false;
    };

    const canSubmit = () => Boolean(view.format && (view.mode === "merge" ||
        (view.sourceBound && view.replaceConfirmed)));

    return {
        getSnapshot: () => view,
        subscribe(subscriber: () => void) {
            subscribers.add(subscriber);
            return () => { subscribers.delete(subscriber); };
        },
        canSubmit,
        setMode(mode: Mode) {
            if (view.status === "idle" && view.mode !== mode) {
                update({ mode, replaceConfirmed: false, failure: view.format ? null : view.failure });
            }
        },
        setConfirmed(confirmed: boolean) {
            if (view.status === "idle") {
                update({ replaceConfirmed: confirmed && view.mode === "replace" && view.sourceBound });
            }
        },
        setPassphrase(passphrase: string) {
            if (view.status === "idle" && view.format === "encrypted") update({ passphrase });
        },
        hidePreview() {
            revealEpoch += 1;
            if (view.previewEntries.length) update({ previewEntries: [] });
        },
        async browse(
            authority: BackupRestoreAuthority | null,
            pick: () => Promise<string | null>,
            inspect: (source: BackupSource) => Promise<{ result: BackupInspection; canReveal: () => boolean }>,
        ) {
            if (view.status !== "idle") return;
            if (!authority?.isCurrent()) {
                update({ failure: "native_backup_preview_failed" });
                return;
            }
            const ticket = ++sequence;
            update({ status: "picking" });
            if (!current(ticket, authority)) return;
            let failure: RestoreFailure = "native_backup_picker_failed";
            try {
                const path = await pick();
                if (!current(ticket, authority) || !path) return;
                selected = null;
                update({ ...empty, mode: view.mode, status: "picking", filePath: path });
                if (!current(ticket, authority)) return;
                failure = "native_backup_preview_failed";
                const reveal = revealEpoch;
                const { expectedHostInstanceId, expectedEpoch } = authority;
                const source = { path, expectedHostInstanceId, expectedEpoch };
                const { result, canReveal } = await inspect(source);
                if (!current(ticket, authority)) return;
                const sourceSha256 = result.source_sha256;
                selected = {
                    authority,
                    source: sourceSha256 ? { ...source, expectedSourceSha256: sourceSha256 } : source,
                };
                update({
                    format: result.encrypted ? "encrypted" : "json",
                    sourceBound: Boolean(sourceSha256),
                    previewEntries: reveal === revealEpoch && canReveal() ? result.entries.map(entry => entry.content) : [],
                });
            } catch {
                if (current(ticket, authority)) update({ failure });
            } finally {
                if (current(ticket, authority)) update({ status: "idle" });
            }
        },
        async submit(write: (request: RestoreRequest) => Promise<BackupImportReceipt>) {
            if (view.status !== "idle" || !canSubmit() || !selected) return null;
            const { authority, source } = selected;
            if (!authority.isCurrent()) {
                retire();
                return null;
            }
            const passphrase = view.format === "encrypted" ? view.passphrase : undefined;
            if (passphrase === "") {
                update({ passphraseError: true });
                return null;
            }
            const ticket = ++sequence;
            const request = { ...source, mode: view.mode, passphrase };
            update({ status: "importing", failure: null, passphraseError: false });
            if (!current(ticket, authority)) return null;
            try {
                const receipt = await write(request);
                if (!current(ticket, authority)) return null;
                retire();
                return receipt;
            } catch (reason) {
                if (current(ticket, authority)) {
                    const code = reason instanceof Error ? reason.message : reason;
                    if (code === "BackupSourceChanged" || code === "backup_source_changed") {
                        selected = null;
                        update({ ...empty, mode: view.mode, filePath: view.filePath, failure: "native_backup_source_changed" });
                    } else {
                        update({ status: "idle", failure: "native_backup_import_failed" });
                    }
                }
                return null;
            }
        },
        retire,
    };
}

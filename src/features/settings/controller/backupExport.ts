export type BackupFormat = "json" | "encrypted";

type Authority = {
    readonly hostInstanceId: string;
    readonly epoch: number;
    isCurrent(): boolean;
};

type ExportRequest = {
    path: string;
    format: BackupFormat;
    passphrase?: string;
    expectedHostInstanceId: string;
    expectedEpoch: number;
};

type ExportView = {
    format: BackupFormat;
    filePath: string;
    passphrase: string;
    confirmation: string;
    passphraseError: boolean;
    confirmationError: boolean;
    failure: "native_backup_picker_failed" | "native_backup_export_failed" | null;
    status: "idle" | "picking" | "exporting";
};

const empty: ExportView = {
    format: "json", filePath: "", passphrase: "", confirmation: "",
    passphraseError: false, confirmationError: false, failure: null, status: "idle",
};

export function createBackupExport(authority: Authority | null) {
    let view = empty;
    let sequence = 0;
    const subscribers = new Set<() => void>();

    const update = (next: Partial<ExportView>) => {
        view = { ...view, ...next };
        subscribers.forEach(subscriber => subscriber());
    };

    const available = (failure: ExportView["failure"]) => {
        if (view.status !== "idle") return false;
        if (authority?.isCurrent()) return true;
        update({ ...empty, failure });
        return false;
    };

    const finish = (ticket: number) => {
        if (ticket !== sequence) return false;
        if (authority?.isCurrent()) return true;
        update(empty);
        return false;
    };

    return {
        getSnapshot: () => view,
        subscribe(subscriber: () => void) {
            subscribers.add(subscriber);
            return () => { subscribers.delete(subscriber); };
        },
        setFormat(format: BackupFormat) {
            if (view.status === "idle" && format !== view.format) update({ ...empty, format });
        },
        setPassphrase(passphrase: string) {
            if (view.status === "idle") update({ passphrase });
        },
        setConfirmation(confirmation: string) {
            if (view.status === "idle") update({ confirmation });
        },
        async choose(pick: (format: BackupFormat) => Promise<string | null>) {
            if (!available("native_backup_picker_failed")) return;
            const ticket = ++sequence;
            const { format } = view;
            update({ status: "picking", failure: null });
            if (!finish(ticket)) return;
            try {
                const path = await pick(format);
                if (finish(ticket)) update({ filePath: path || view.filePath, status: "idle" });
            } catch {
                if (finish(ticket)) update({ status: "idle", failure: "native_backup_picker_failed" });
            }
        },
        async submit(write: (request: ExportRequest) => Promise<void>) {
            if (!available("native_backup_export_failed") || !authority) return false;
            const { filePath, format, passphrase, confirmation } = view;
            const encrypted = format === "encrypted";
            const passphraseError = encrypted && Array.from(passphrase).length < 12;
            const confirmationError = encrypted && passphrase !== confirmation;
            if (!filePath || passphraseError || confirmationError) {
                update({ passphraseError, confirmationError });
                return false;
            }

            const ticket = ++sequence;
            update({ status: "exporting", passphraseError: false, confirmationError: false, failure: null });
            if (!finish(ticket)) return false;
            try {
                await write({
                    path: filePath, format, passphrase: encrypted ? passphrase : undefined,
                    expectedHostInstanceId: authority.hostInstanceId, expectedEpoch: authority.epoch,
                });
                if (!finish(ticket)) return false;
                update(empty);
                return true;
            } catch {
                if (finish(ticket)) update({ status: "idle", failure: "native_backup_export_failed" });
                return false;
            }
        },
        retire() {
            sequence += 1;
            update(empty);
        },
    };
}

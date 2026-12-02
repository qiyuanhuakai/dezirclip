export interface BackupRestoreAuthority {
    readonly expectedHostInstanceId: string;
    readonly expectedEpoch: number;
    isCurrent(): boolean;
}

interface Source {
    readonly path: string;
    readonly authority: BackupRestoreAuthority;
}

interface Inspection {
    readonly source: Source;
    readonly sourceSha256?: string;
}

export function createBackupRestore() {
    let picker = 0;
    let selected: Source | null = null;
    let inspected: Inspection | null = null;
    let importing: Source | null = null;

    return {
        beginPicker(): number {
            return ++picker;
        },
        pickerIsCurrent(request: number): boolean {
            return request === picker;
        },
        select(request: number, path: string, authority: BackupRestoreAuthority): Source | null {
            if (request !== picker || !authority.isCurrent() || importing) return null;
            inspected = null;
            selected = { path, authority };
            return selected;
        },
        acceptInspection(source: Source, sourceSha256?: string): boolean {
            if (selected !== source || inspected || !source.authority.isCurrent()) return false;
            inspected = { source, sourceSha256 };
            return true;
        },
        sourceBound(): boolean {
            return Boolean(inspected?.sourceSha256);
        },
        beginImport(mode: "merge" | "replace") {
            if (!inspected || importing) return null;
            const { source, sourceSha256 } = inspected;
            if (!source.authority.isCurrent() || (mode === "replace" && !sourceSha256)) return null;
            importing = source;
            const { expectedHostInstanceId, expectedEpoch } = source.authority;
            return {
                path: source.path, expectedHostInstanceId, expectedEpoch,
                ...(sourceSha256 ? { expectedSourceSha256: sourceSha256 } : {}),
            };
        },
        finishImport(): boolean {
            const source = importing;
            importing = null;
            return source !== null && source === inspected?.source && source.authority.isCurrent();
        },
        clear(): void {
            picker++;
            selected = inspected = null;
        },
    };
}

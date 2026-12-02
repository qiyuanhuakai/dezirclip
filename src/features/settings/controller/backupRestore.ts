export interface BackupRestoreAuthority {
    readonly expectedHostInstanceId: string;
    readonly expectedEpoch: number;
    isCurrent(): boolean;
}

interface Source {
    readonly path: string;
    readonly authority: BackupRestoreAuthority;
}

export function createBackupRestore() {
    let picker = 0;
    let selected: Source | null = null;
    let inspected: Source | null = null;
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
        acceptInspection(source: Source): boolean {
            if (selected !== source || inspected || !source.authority.isCurrent()) return false;
            inspected = source;
            return true;
        },
        beginImport(): { path: string; expectedHostInstanceId: string; expectedEpoch: number } | null {
            if (!inspected || importing || !inspected.authority.isCurrent()) return null;
            importing = inspected;
            const { expectedHostInstanceId, expectedEpoch } = inspected.authority;
            return { path: inspected.path, expectedHostInstanceId, expectedEpoch };
        },
        finishImport(): boolean {
            const source = importing;
            importing = null;
            return source !== null && source === inspected && source.authority.isCurrent();
        },
        clear(): void {
            picker++;
            selected = inspected = null;
        },
    };
}

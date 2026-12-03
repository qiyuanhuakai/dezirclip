import { errorMessage } from "../../../shared/lib/errorMessage";

type ThemeTarget = { readonly id: string; readonly name: string };
type ThemeAction = { kind: "import" } | { kind: "export" | "remove"; theme: ThemeTarget };

interface ThemeFilePorts {
    isCurrent(): boolean;
    pickImport(): Promise<string | null>;
    pickExport(id: string): Promise<string | null>;
    confirmRemoval(name: string): Promise<boolean>;
    importTheme(path: string): Promise<string>;
    exportTheme(id: string, path: string): Promise<void>;
    removeTheme(id: string): Promise<void>;
    refreshCatalog(isCurrent: () => boolean): Promise<void>;
    currentTheme(): string;
    chooseTheme(value: string): void | Promise<void>;
}

interface ThemeFileState {
    busy: boolean;
    error: string | null;
    notice: "theme_imported" | "theme_exported" | null;
}

const idle: ThemeFileState = { busy: false, error: null, notice: null };

export function createThemeFiles() {
    let state = idle;
    let sequence = 0;
    const listeners = new Set<() => void>();
    const update = (next: ThemeFileState) => {
        state = next;
        listeners.forEach(listener => listener());
    };

    return {
        getSnapshot: () => state,
        subscribe(listener: () => void) {
            listeners.add(listener);
            return () => { listeners.delete(listener); };
        },
        async refresh(ports: Pick<ThemeFilePorts, "isCurrent" | "refreshCatalog">) {
            if (state.busy) return;
            const ticket = ++sequence;
            const current = () => ticket === sequence && ports.isCurrent();
            try {
                if (current()) await ports.refreshCatalog(current);
            } catch {
                if (current()) update({ ...state, error: "" });
            }
        },
        async change(action: ThemeAction, ports: ThemeFilePorts) {
            if (state.busy || !ports.isCurrent()) return;
            const ticket = ++sequence;
            const current = () => ticket === sequence && ports.isCurrent();
            let notice: ThemeFileState["notice"] = null;
            let error: ThemeFileState["error"] = null;
            update({ ...idle, busy: true });
            if (ticket !== sequence) return;
            try {
                if (!current()) return;
                switch (action.kind) {
                    case "import": {
                        const path = await ports.pickImport();
                        if (!path || !current()) return;
                        const id = await ports.importTheme(path);
                        if (!current()) return;
                        await ports.refreshCatalog(current);
                        if (!current()) return;
                        await ports.chooseTheme(`custom:${id}`);
                        notice = "theme_imported";
                        break;
                    }
                    case "export": {
                        const path = await ports.pickExport(action.theme.id);
                        if (!path || !current()) return;
                        await ports.exportTheme(action.theme.id, path);
                        notice = "theme_exported";
                        break;
                    }
                    case "remove": {
                        if (!await ports.confirmRemoval(action.theme.name) || !current()) return;
                        await ports.removeTheme(action.theme.id);
                        if (!current()) return;
                        await ports.refreshCatalog(current);
                        if (current() && ports.currentTheme() === `custom:${action.theme.id}`) {
                            await ports.chooseTheme("mica");
                        }
                        break;
                    }
                }
            } catch (reason) {
                error = errorMessage(reason);
            } finally {
                if (ticket === sequence) update(current() ? { busy: false, error, notice } : idle);
            }
        },
        retire() {
            sequence++;
            if (state !== idle) update(idle);
        },
    };
}

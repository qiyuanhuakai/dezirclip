import { normalizeShortcutForCompare as normalize } from "../../../shared/lib/shortcutKeys";

type ActionMode = "sequential" | "rich" | "search";
type HotkeyMode = "main" | ActionMode;
type Bindings = Record<HotkeyMode, string> & { sequentialMode: boolean };
type Notice =
    | { kind: "conflict"; mode: HotkeyMode }
    | { kind: "unavailable"; value?: string; error?: unknown }
    | { kind: "register"; error: unknown; main: boolean };
type Change =
    | { kind: "replace" | "remove"; value: string }
    | { kind: "add"; value: string; skipAvailabilityCheck?: boolean }
    | { kind: "action"; mode: ActionMode; value: string };

type ChangePorts = {
    isCurrent(): boolean;
    testAvailable(value: string): Promise<boolean>;
    registerMain(value: string): Promise<void>;
    saveMain?(value: string): void;
    registerAction(mode: ActionMode, value: string): Promise<void>;
    apply(mode: HotkeyMode, value: string): void;
    finishRecording(): void;
    notify(notice: Notice): void;
    availabilityError(value: string, error: unknown): Error;
};

const parseMain = (value: string) => value.split(/[\r\n]+/).map(item => item.trim()).filter(Boolean);

export function createHotkeyConfiguration(initial: Bindings) {
    let bindings = initial;
    let rendered = initial;
    let tail = Promise.resolve();

    function conflict(value: string, mode: HotkeyMode): HotkeyMode | null {
        if (!value) return null;
        const candidate = normalize(value);
        if (mode !== "main" && parseMain(bindings.main).some(item => normalize(item) === candidate)) return "main";
        if (mode !== "sequential" && bindings.sequentialMode && candidate === normalize(bindings.sequential)) return "sequential";
        if (mode !== "rich" && candidate === normalize(bindings.rich)) return "rich";
        if (mode !== "search" && candidate === normalize(bindings.search)) return "search";
        return null;
    }

    async function changeMain(change: Exclude<Change, { kind: "action" }>, ports: ChangePorts) {
        const existing = parseMain(bindings.main);
        const value = change.kind === "add" ? change.value.trim() : change.value;
        if (change.kind === "add" && !value) return false;
        const removing = change.kind === "remove";
        if (!removing) {
            const conflictingMode = conflict(value, "main");
            if (conflictingMode) {
                ports.notify({ kind: "conflict", mode: conflictingMode });
                ports.finishRecording();
                return false;
            }
            if (value && !(change.kind === "add" && change.skipAvailabilityCheck)) {
                try {
                    await ports.testAvailable(value);
                } catch (error) {
                    if (!ports.isCurrent()) return false;
                    ports.finishRecording();
                    if (change.kind === "add") throw ports.availabilityError(value, error);
                    ports.notify({ kind: "unavailable", value, error });
                    return false;
                }
            }
            if (!ports.isCurrent()) return false;
        }

        const matches = (item: string) => normalize(item) === normalize(value);
        let next = parseMain(value);
        if (removing) {
            next = existing.filter(item => !matches(item));
            if (next.length === existing.length) return false;
        } else if (change.kind === "add") {
            if (existing.some(matches)) {
                ports.finishRecording();
                return true;
            }
            next = [...existing, value];
        }

        const serialized = next.join("\n");
        if (ports.saveMain) {
            bindings = { ...bindings, main: serialized };
            ports.apply("main", serialized);
            ports.saveMain(serialized);
            try {
                await ports.registerMain(serialized);
            } catch (error) {
                if (serialized && ports.isCurrent()) ports.notify({ kind: "register", error, main: true });
            }
        } else {
            await ports.registerMain(serialized);
            if (!ports.isCurrent()) return false;
            bindings = { ...bindings, main: serialized };
            ports.apply("main", serialized);
        }
        if (!ports.isCurrent()) return false;
        if (!removing) ports.finishRecording();
        return true;
    }

    async function changeAction({ mode, value }: Extract<Change, { kind: "action" }>, ports: ChangePorts) {
        if (normalize(value) === normalize(bindings[mode])) return false;
        const conflictingMode = conflict(value, mode);
        if (conflictingMode) {
            ports.notify({ kind: "conflict", mode: conflictingMode });
            return false;
        }
        try {
            const available = !value || await ports.testAvailable(value);
            if (!ports.isCurrent()) return false;
            if (!available) {
                ports.notify({ kind: "unavailable" });
                return false;
            }
            await ports.registerAction(mode, value);
            if (!ports.isCurrent()) return false;
            bindings = { ...bindings, [mode]: value };
            ports.apply(mode, value);
            return true;
        } catch (error) {
            if (ports.isCurrent()) ports.notify({ kind: "register", error, main: false });
            return false;
        }
    }

    return {
        conflict,
        sync(values: Bindings) {
            // A transaction can publish two changes before React presents the first one.
            for (const mode of ["main", "sequential", "rich", "search"] as const) {
                if (values[mode] !== rendered[mode]) bindings = { ...bindings, [mode]: values[mode] };
            }
            bindings = { ...bindings, sequentialMode: values.sequentialMode };
            rendered = values;
        },
        change(change: Change, ports: ChangePorts) {
            const next = tail.then(() => {
                if (!ports.isCurrent()) return false;
                return change.kind === "action" ? changeAction(change, ports) : changeMain(change, ports);
            });
            tail = next.then(() => {}, () => {});
            return next;
        },
    };
}

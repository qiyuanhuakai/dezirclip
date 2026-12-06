export interface CliInfo {
    readonly cli_path: string | null;
    readonly cli_version: string;
    readonly skill_path: string | null;
    readonly theme_skill_path: string | null;
    readonly cli_on_path: boolean;
    readonly cli_registered_for_user: boolean;
    readonly path_cli_path: string | null;
    readonly path_cli_version: string | null;
    readonly cli_path_conflict: boolean;
}

export interface CliPathResult {
    readonly path_entry: string;
    readonly already_linked: boolean;
    readonly requires_new_terminal: boolean;
}

export type Skill = "dzc-cli" | "dezirclip-theme";
type Action = "read" | "register" | Skill;
type Phase = "idle" | "loading" | "ready" | "failed";

type Notice = {
    readonly key: "cli_path_added" | "cli_path_already_linked" | "cli_path_added_restart";
    readonly path: string;
} | {
    readonly key: "cli_path_add_failed" | "open_skill_folder_failed";
    readonly error: string;
};

interface Snapshot {
    readonly info: CliInfo | null;
    readonly phase: Phase;
    readonly pending: Action | null;
    readonly notice: Notice | null;
}

interface Operations {
    read(): Promise<CliInfo>;
    register(): Promise<CliPathResult>;
    open(skill: Skill): Promise<unknown>;
}

export function cliStatus({ info, phase }: Snapshot) {
    switch (phase) {
        case "idle":
        case "loading": return "processing";
        case "failed": return "cli_info_load_failed";
    }
    if (info?.cli_path_conflict) return "cli_path_other_copy_badge";
    if (info?.cli_on_path) return "cli_path_ready_badge";
    if (info?.cli_registered_for_user) return "cli_path_registered_badge";
    return info?.cli_path ? "cli_path_missing_badge" : "cli_path_not_found_badge";
}

export function guidePath(info: CliInfo | null, skill: Skill): string | null {
    return (skill === "dzc-cli" ? info?.skill_path : info?.theme_skill_path) || null;
}

function errorText(error: unknown) {
    return error instanceof Error ? error.message : String(error);
}

// Installation state belongs to this desktop process, including when Tools is collapsed.
export class CliToolsController {
    private snapshot: Snapshot = { info: null, phase: "idle", pending: null, notice: null };
    private readonly listeners = new Set<() => void>();

    constructor(private readonly operations: Operations) {}

    getSnapshot = () => this.snapshot;

    subscribe = (listener: () => void) => {
        this.listeners.add(listener);
        return () => { this.listeners.delete(listener); };
    };

    private update(state: Partial<Snapshot>) {
        this.snapshot = { ...this.snapshot, ...state };
        this.listeners.forEach(listener => listener());
    }

    private async read() {
        this.update({ phase: "loading", pending: "read" });
        try {
            const info = await this.operations.read();
            this.update({ info, phase: "ready", pending: null });
        } catch {
            this.update({ phase: "failed", pending: null });
        }
    }

    async load(retry = false) {
        if (!this.snapshot.pending && this.snapshot.phase === (retry ? "failed" : "idle")) {
            await this.read();
        }
    }

    async register() {
        if (this.snapshot.pending || cliStatus(this.snapshot) !== "cli_path_missing_badge") return;
        this.update({ pending: "register", notice: null });
        try {
            const result = await this.operations.register();
            const key = result.already_linked ? "cli_path_already_linked"
                : result.requires_new_terminal ? "cli_path_added_restart" : "cli_path_added";
            this.update({ notice: { key, path: result.path_entry } });
        } catch (error) {
            this.update({ notice: { key: "cli_path_add_failed", error: errorText(error) } });
        }
        // A transport error can arrive after the platform has already installed the entry.
        await this.read();
    }

    async open(skill: Skill) {
        if (this.snapshot.pending || !guidePath(this.snapshot.info, skill)) return;
        this.update({ pending: skill });
        try {
            await this.operations.open(skill);
        } catch (error) {
            this.update({ notice: { key: "open_skill_folder_failed", error: errorText(error) } });
        } finally {
            this.update({ pending: null });
        }
    }
}

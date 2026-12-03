export type FileDropAccess = {
  readonly epoch: number;
  readonly hostInstanceId: string;
  isCurrent(): boolean;
};

type FileDropTarget =
  | { kind: "history" }
  | { kind: "favorites"; importPaths(paths: string[], access: FileDropAccess): Promise<void> };

interface FileDropPort {
  access(): FileDropAccess | null;
  copy(paths: string[], access: FileDropAccess): Promise<boolean>;
  saved(): void;
  failed(error: unknown): void;
}

export function createFileDropController(port: FileDropPort) {
  const pending = new Set<string>();

  return async function drop(paths: readonly string[], target: FileDropTarget, viewIsCurrent: () => boolean) {
    if (!viewIsCurrent() || paths.length === 0 || paths.length > 256) return;
    const distinct = [...new Set(paths)];
    const key = JSON.stringify([...distinct].sort());
    if (pending.has(key)) return;
    const access = port.access();
    if (!access) {
      if (target.kind === "history") port.failed(new Error("PrivacyStateUnavailable"));
      return;
    }

    const isCurrent = () => viewIsCurrent() && access.isCurrent();
    const boundAccess = { ...access, isCurrent };
    if (!isCurrent()) return;
    pending.add(key);
    try {
      if (target.kind === "favorites") {
        await target.importPaths(distinct, boundAccess);
      } else {
        const saved = await port.copy(distinct, boundAccess);
        if (saved && isCurrent()) port.saved();
      }
    } catch (error) {
      if (isCurrent()) port.failed(error);
    } finally {
      pending.delete(key);
    }
  };
}

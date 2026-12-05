export interface FavoriteAccess {
  readonly epoch: number;
  readonly hostInstanceId: string;
  isCurrent(): boolean;
}

export type FavoriteInput =
  | { readonly path: string }
  | { readonly dataUrl: string; readonly fileName?: string };

interface FavoritesPort {
  list(access: FavoriteAccess): Promise<string[]>;
  importPath(path: string, access: FavoriteAccess): Promise<string>;
  importData(dataUrl: string, access: FavoriteAccess, fileName?: string): Promise<string>;
  remove(path: string, access: FavoriteAccess): Promise<void>;
}

interface FavoritesView {
  order(): readonly string[];
  publish(order: string[]): void;
  reportFailure(failed: boolean): void;
}

export const favoriteImageExtensions = ["png", "jpg", "jpeg", "webp", "gif"] as const;
const extensions = new Set<string>(favoriteImageExtensions);

export function isFavoriteImagePath(path: string): boolean {
  return extensions.has(path.split(".").pop()?.toLowerCase() ?? "");
}

export function favoritePaths(paths: readonly string[]): string[] {
  return [...new Set(paths.map(path => path.trim()).filter(isFavoriteImagePath))];
}

export function createEmojiFavorites(port: FavoritesPort, view: FavoritesView) {
  let generation = 0;
  let readRevision = 0;
  let reading = false;
  let pendingWrite = Promise.resolve();
  const current = (owner: number, access: FavoriteAccess) => owner === generation && access.isCurrent();
  const publish = (order: string[]) => {
    const previous = view.order();
    if (order.length !== previous.length || order.some((path, index) => previous[index] !== path)) {
      view.publish(order);
    }
  };

  function cancelRead() {
    readRevision++;
    reading = false;
  }

  async function reconcile(access: FavoriteAccess) {
    const owner = generation;
    const request = ++readRevision;
    const isCurrent = () => current(owner, access) && readRevision === request;
    reading = true;
    try {
      await pendingWrite;
      if (!isCurrent()) return;
      const paths = favoritePaths(await port.list(access));
      if (!isCurrent()) return;
      const present = new Set(paths);
      publish(favoritePaths([...view.order().filter(path => present.has(path)), ...paths]));
    } catch {
      if (isCurrent()) view.reportFailure(true);
    } finally {
      if (readRevision === request) reading = false;
    }
  }

  const mutate = (access: FavoriteAccess, work: (isCurrent: () => boolean) => Promise<void>) => {
    const owner = generation;
    const isCurrent = () => current(owner, access);
    if (!isCurrent()) return Promise.resolve();
    const request = pendingWrite.then(async () => {
      if (!isCurrent()) return;
      try {
        await work(isCurrent);
      } catch {
        if (isCurrent()) view.reportFailure(true);
      }
    });
    pendingWrite = request;
    if (reading) void reconcile(access);
    return request;
  };

  const importItems = (items: readonly FavoriteInput[], access: FavoriteAccess) => {
    const sources = new Set<string>();
    return mutate(access, async isCurrent => {
      const imported: string[] = [];
      let failed = false;
      for (const item of items) {
        if (!isCurrent()) return;
        const key = "path" in item ? item.path.trim() : item.dataUrl.trim();
        if (!key || sources.has(key)) continue;
        sources.add(key);
        try {
          const saved = "path" in item
            ? await port.importPath(key, access)
            : await port.importData(key, access, item.fileName);
          if (saved) imported.push(saved);
          else failed = true;
        } catch {
          failed = true;
        }
      }
      if (!isCurrent()) return;
      view.reportFailure(failed);
      if (imported.length > 0) publish(favoritePaths([...view.order(), ...imported]));
    });
  };

  return {
    bind(access: FavoriteAccess): FavoriteAccess {
      const owner = generation;
      return { ...access, isCurrent: () => current(owner, access) };
    },
    cancelRead,
    invalidate() {
      generation++;
      cancelRead();
    },
    reconcile,
    import: importItems,
    importPaths(paths: readonly string[], access: FavoriteAccess) {
      const items = favoritePaths(paths).map(path => ({ path }));
      return items.length ? importItems(items, access) : Promise.resolve();
    },
    remove(path: string, access: FavoriteAccess) {
      return mutate(access, async isCurrent => {
        await port.remove(path, access);
        if (!isCurrent()) return;
        view.reportFailure(false);
        publish(view.order().filter(favorite => favorite !== path));
      });
    },
  };
}

import { isFavoriteImagePath, type FavoriteAccess, type FavoriteInput } from "../emojiFavorites";

export interface FavoriteDropFile {
    name: string;
    mediaType: string;
    path?: string;
    read(signal: AbortSignal): Promise<string>;
}

export interface FavoriteDropInput {
    files: readonly FavoriteDropFile[];
    urls: readonly string[];
}

interface FavoriteDropPorts {
    readUrl(url: string, signal: AbortSignal): Promise<string | null>;
    import(sources: readonly FavoriteInput[], access: FavoriteAccess): Promise<void>;
    fileFailed(error: unknown): void;
}

export function createFavoriteDrop(ports: FavoriteDropPorts) {
    const pending = new Set<AbortController>();

    async function prepareFiles(files: readonly FavoriteDropFile[], signal: AbortSignal, current: () => boolean) {
        const sources: FavoriteInput[] = [];
        for (const file of files) {
            if (!current()) break;
            if (!file.mediaType.startsWith("image/") && !isFavoriteImagePath(file.name)) continue;
            if (file.path) {
                const path = file.path.trim();
                if (isFavoriteImagePath(path)) sources.push({ path });
                continue;
            }
            try {
                sources.push({ dataUrl: await file.read(signal), fileName: file.name });
            } catch (error) {
                if (current()) ports.fileFailed(error);
            }
        }
        return sources;
    }

    async function prepareUrls(urls: readonly string[], signal: AbortSignal) {
        const unique = [...new Set(urls.map(url => url.trim()))];
        const sources: FavoriteInput[] = unique.filter(url => url.startsWith("data:")).map(dataUrl => ({ dataUrl }));
        const remote = unique.filter(url => url.startsWith("http://") || url.startsWith("https://"));
        const read = await Promise.all(remote.map(async url => {
            try {
                return await ports.readUrl(url, signal);
            } catch {
                return null;
            }
        }));
        for (const dataUrl of read) {
            if (dataUrl) sources.push({ dataUrl });
        }
        return sources;
    }

    return {
        async drop(input: FavoriteDropInput, access: FavoriteAccess) {
            if (!access.isCurrent()) return;
            const request = new AbortController();
            pending.add(request);
            const current = () => !request.signal.aborted && access.isCurrent();
            try {
                const sources = input.files.length
                    ? await prepareFiles(input.files, request.signal, current)
                    : await prepareUrls(input.urls, request.signal);
                if (sources.length && current()) await ports.import(sources, { ...access, isCurrent: current });
            } finally {
                pending.delete(request);
            }
        },
        retire() {
            for (const request of pending) request.abort();
            pending.clear();
        },
    };
}

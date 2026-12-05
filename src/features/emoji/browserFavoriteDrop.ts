import type { FavoriteDropFile, FavoriteDropInput } from "./controller/favoriteDrop";

function dataUrl(blob: Blob, signal: AbortSignal): Promise<string> {
    return new Promise((resolve, reject) => {
        signal.throwIfAborted();
        const reader = new FileReader();
        const abort = () => reader.abort();
        const cleanup = () => signal.removeEventListener("abort", abort);
        reader.onload = () => {
            cleanup();
            if (typeof reader.result === "string") resolve(reader.result);
            else reject(new Error("Invalid file result"));
        };
        reader.onerror = () => {
            cleanup();
            reject(reader.error ?? new Error("File read failed"));
        };
        reader.onabort = () => {
            cleanup();
            reject(signal.reason);
        };
        signal.addEventListener("abort", abort, { once: true });
        try {
            reader.readAsDataURL(blob);
        } catch (error) {
            cleanup();
            reject(error);
        }
    });
}

export async function readFavoriteDropUrl(url: string, signal: AbortSignal): Promise<string | null> {
    const response = await fetch(url, { signal });
    return response.ok ? dataUrl(await response.blob(), signal) : null;
}

function readHtmlUrls(html: string): string[] {
    if (!html) return [];
    try {
        const doc = new DOMParser().parseFromString(html, "text/html");
        const urls: string[] = [];
        for (const item of [...doc.querySelectorAll("img"), ...doc.querySelectorAll("source")]) {
            const source = item.getAttribute("src");
            const firstSource = item.getAttribute("srcset")?.split(",")[0]?.trim().split(/\s+/)[0];
            if (source) urls.push(source);
            if (firstSource) urls.push(firstSource);
        }
        for (const item of doc.querySelectorAll("a[href]")) {
            const href = item.getAttribute("href");
            if (href) urls.push(href);
        }
        return urls;
    } catch {
        return [];
    }
}

function inputFile(file: File & { path?: string }): FavoriteDropFile {
    return { name: file.name, mediaType: file.type, path: file.path, read: signal => dataUrl(file, signal) };
}

export function readFavoriteDrop(transfer: DataTransfer): FavoriteDropInput {
    const files = Array.from(transfer.files ?? []);
    if (!files.length) {
        for (const item of Array.from(transfer.items ?? [])) {
            if (item.kind !== "file") continue;
            const file = item.getAsFile();
            if (file) files.push(file);
        }
    }
    if (files.length) return { files: files.map(inputFile), urls: [] };
    const links = transfer.getData("text/uri-list").split(/\r?\n/).map(line => line.trim()).filter(line => !line.startsWith("#"));
    return { files: [], urls: [...links, ...readHtmlUrls(transfer.getData("text/html")), transfer.getData("text/plain")] };
}

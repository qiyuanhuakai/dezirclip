import type { desktopHistory } from '../../../shared/desktop/history';
import type { ClipboardEntry } from '../../../shared/types';
import { reuseUnchangedEntries } from '../../../shared/lib/reuseUnchanged';
import type { TagInfo, TagItemsPage, TagSort } from '../types';

type ListAccess = NonNullable<Parameters<typeof desktopHistory.tagPage>[0]>;
type TagLibraryPorts = Pick<typeof desktopHistory, 'tagPage' | 'tagCounts' | 'tagColors'> & {
    listAccess(): ListAccess | null;
};

const EMPTY_PAGE: TagItemsPage = { items: [], total: 0, has_more: false, next_offset: null };
const PAGE_SIZE = 60;

interface TagLibraryState {
    tags: TagInfo[];
    colors: Record<string, string>;
    selectedTag: string | null;
    query: string;
    sortBy: TagSort;
    contentRevision: number;
    page: TagItemsPage;
    deletions: ReadonlySet<number>;
    loading: boolean;
    loadingMore: boolean;
    metadataLoading: boolean;
    metadataError: boolean;
    error: boolean;
}

export function createTagLibrary(ports: TagLibraryPorts) {
    let state: TagLibraryState = {
        tags: [], colors: {}, selectedTag: null, query: '', sortBy: 'time',
        contentRevision: 0, page: EMPTY_PAGE, deletions: new Set(),
        loading: false, loadingMore: false, metadataLoading: true, metadataError: false, error: false,
    };
    let active = false;
    let privacyGeneration: number | null = null;
    let pageRequest = 0;
    let catalogRequest = 0;
    let selectionEpoch = 0;
    let firstCatalog = true;
    let reconciling = false;
    let composing = false;
    let debouncedQuery = '';
    let queryTimer: ReturnType<typeof setTimeout> | undefined;
    let refreshTimer: ReturnType<typeof setTimeout> | undefined;
    let catalogTimer: ReturnType<typeof setTimeout> | undefined;
    const subscribers = new Set<() => void>();

    const publish = (next: Partial<TagLibraryState>) => {
        state = { ...state, ...next };
        subscribers.forEach(notify => notify());
    };

    const cancelPage = () => {
        pageRequest += 1;
        reconciling = false;
    };

    const emptyPage = () => ({
        page: EMPTY_PAGE, deletions: new Set<number>(), loading: false, loadingMore: false, error: false,
    });

    const acceptPage = (page: TagItemsPage) => ({
        ...page, items: reuseUnchangedEntries(state.page.items, page.items),
    });

    const readPage = async (append = false) => {
        if (!active || privacyGeneration === null) return;
        const { selectedTag, query, sortBy, page, loading, loadingMore, error } = state;
        if (!selectedTag) return;
        if (append && (reconciling || loading || loadingMore || error || !page.has_more || page.next_offset === null)) return;
        const startOffset = append ? page.next_offset : 0;
        if (startOffset === null) return;
        const access = ports.listAccess();
        if (!access?.isCurrent()) return;
        const request = ++pageRequest;
        const current = () => active && request === pageRequest && access.isCurrent();
        if (!append) reconciling = false;
        if (composing || debouncedQuery !== query) {
            publish({ loading: page.items.length === 0, loadingMore: false, error: false });
            return;
        }
        reconciling = !append;
        publish(append ? { loadingMore: true } : { loading: page.items.length === 0, loadingMore: false, error: false });
        try {
            let next = EMPTY_PAGE;
            let offset = startOffset;
            const items: ClipboardEntry[] = [];
            do {
                next = await ports.tagPage(access, { tag: selectedTag, query, sortBy, limit: PAGE_SIZE, offset });
                if (!current()) return;
                items.push(...next.items);
                if (append || !next.has_more || next.next_offset === null || next.next_offset <= offset) break;
                offset = next.next_offset;
            } while (items.length < Math.max(PAGE_SIZE, page.items.length));

            if (append) {
                const known = new Set(page.items.map(item => item.id));
                next = { ...next, items: [...page.items, ...items.filter(item => !known.has(item.id))] };
            } else {
                next = { ...next, items };
            }
            publish({ page: acceptPage(next) });
        } catch {
            if (current()) publish({ error: true });
        } finally {
            if (current()) {
                reconciling = false;
                publish({ loading: false, loadingMore: false });
            }
        }
    };

    const selectTag = (name: string | null) => {
        if (name === state.selectedTag) return;
        selectionEpoch += 1;
        cancelPage();
        publish({ ...emptyPage(), selectedTag: name });
        void readPage();
    };

    const readCatalog = async () => {
        if (!active || privacyGeneration === null) return;
        const access = ports.listAccess();
        if (!access?.isCurrent()) return;
        const request = ++catalogRequest;
        const selection = selectionEpoch;
        const current = () => active && request === catalogRequest && access.isCurrent();
        publish({ metadataLoading: true });
        try {
            const [counts, colors] = await Promise.all([ports.tagCounts(access), ports.tagColors()]);
            if (!current()) return;
            const tags = Object.entries(counts).map(([name, count]) => ({ name, count }))
                .sort((a, b) => b.count - a.count || a.name.localeCompare(b.name));
            const initial = firstCatalog;
            firstCatalog = false;
            publish({ tags, colors: colors ?? {}, metadataError: false });
            if (selection === selectionEpoch && !tags.some(tag => tag.name === state.selectedTag)) {
                selectTag(initial && state.selectedTag === null ? tags[0]?.name ?? null : null);
            }
        } catch {
            if (current()) publish({ metadataError: true });
        } finally {
            if (current()) publish({ metadataLoading: false });
        }
    };

    const refresh = () => {
        if (!active || refreshTimer !== undefined) return;
        refreshTimer = setTimeout(() => {
            refreshTimer = undefined;
            publish({ contentRevision: state.contentRevision + 1 });
            void readPage();
            void readCatalog();
        }, 120);
    };

    const refreshMetadata = () => {
        if (!active || catalogTimer !== undefined) return;
        catalogTimer = setTimeout(() => {
            catalogTimer = undefined;
            void readCatalog();
        }, 120);
    };

    const readQueryWhenReady = () => {
        clearTimeout(queryTimer);
        void readPage();
        // Intermediate IME text never becomes a Host search.
        if (composing || state.query === debouncedQuery) return;
        queryTimer = setTimeout(() => {
            debouncedQuery = state.query;
            void readPage();
        }, 300);
    };

    return {
        getSnapshot: () => state,
        subscribe(notify: () => void) {
            subscribers.add(notify);
            return () => { subscribers.delete(notify); };
        },
        start() { active = true; },
        stop() {
            active = false;
            privacyGeneration = null;
            cancelPage();
            catalogRequest += 1;
            clearTimeout(queryTimer);
            clearTimeout(refreshTimer);
            clearTimeout(catalogTimer);
            queryTimer = refreshTimer = catalogTimer = undefined;
        },
        setPrivacy(generation: number | null) {
            if (!active || privacyGeneration === generation) {
                if (active && generation === null && state.metadataLoading) publish({ metadataLoading: false });
                return;
            }
            privacyGeneration = generation;
            cancelPage();
            catalogRequest += 1;
            if (generation === null) {
                publish({ ...emptyPage(), tags: [], colors: {}, metadataLoading: false, contentRevision: state.contentRevision + 1 });
            } else {
                readQueryWhenReady();
                void readCatalog();
            }
        },
        selectTag,
        setQuery(query: string) {
            if (query === state.query) return;
            cancelPage();
            publish({ ...emptyPage(), query });
            readQueryWhenReady();
        },
        setIsComposing(next: boolean) {
            if (next === composing) return;
            composing = next;
            readQueryWhenReady();
        },
        setSortBy(sortBy: TagSort) {
            if (sortBy === state.sortBy) return;
            cancelPage();
            publish({ ...emptyPage(), sortBy });
            void readPage();
        },
        loadMore: () => { void readPage(true); },
        refresh,
        refreshMetadata,
        removeItems(ids: ReadonlySet<number>, deletedCount?: number) {
            if (!active || privacyGeneration === null) return;
            const interrupted = reconciling || state.loadingMore;
            cancelPage();
            const { page, deletions } = state;
            const items = page.items.filter(item => !ids.has(item.id));
            const removed = page.items.length - items.length;
            const known = new Set(page.items.map(item => item.id));
            const alreadyRemoved = [...ids].filter(id => deletions.has(id)).length;
            const unknown = [...ids].some(id => !known.has(id) && !deletions.has(id));
            const total = Math.max(0, page.total - removed);
            const nextDeletions = removed ? new Set([...deletions, ...[...ids].filter(id => known.has(id))]) : deletions;
            publish({
                page: { ...page, items, total, has_more: page.has_more && total > items.length,
                    next_offset: page.next_offset === null ? null : Math.max(0, page.next_offset - removed) },
                deletions: nextDeletions, loading: false, loadingMore: false,
            });
            refreshMetadata();
            if (interrupted || unknown || (deletedCount !== undefined && deletedCount > removed + alreadyRemoved)) refresh();
        },
    };
}

import { afterEach, describe, expect, it, vi } from 'vitest';
import type { ClipboardEntry } from '../../../shared/types';
import type { TagItemsPage } from '../types';
import { createTagLibrary } from './tagLibrary';

function deferred<T>() {
    let resolve!: (value: T) => void;
    const promise = new Promise<T>(accept => { resolve = accept; });
    return { promise, resolve };
}

function page(ids: number[], total = ids.length, next: number | null = null): TagItemsPage {
    return {
        items: ids.map(id => ({ id, content: String(id) } as ClipboardEntry)),
        total, has_more: next !== null, next_offset: next,
    };
}

const settle = () => vi.advanceTimersByTimeAsync(0);

function library() {
    let epoch = 1;
    const tagPage = vi.fn<Parameters<typeof createTagLibrary>[0]['tagPage']>().mockResolvedValue(page([]));
    const tagCounts = vi.fn<Parameters<typeof createTagLibrary>[0]['tagCounts']>().mockResolvedValue({ work: 4, personal: 2 });
    const tagColors = vi.fn<Parameters<typeof createTagLibrary>[0]['tagColors']>().mockResolvedValue({ work: '#2468ae' });
    const controller = createTagLibrary({
        tagPage, tagCounts, tagColors,
        listAccess: () => {
            const captured = epoch;
            return { epoch: captured, isCurrent: () => captured === epoch };
        },
    });
    controller.start();
    return {
        controller, tagPage, tagCounts, tagColors,
        revoke: () => { epoch += 1; controller.setPrivacy(null); },
    };
}

afterEach(() => vi.useRealTimers());

describe('tag library controller', () => {
    it('auto-selects the first tag and ignores results for a retired selection', async () => {
        vi.useFakeTimers();
        const { controller, tagPage } = library();
        const work = deferred<TagItemsPage>();
        tagPage.mockReturnValueOnce(work.promise).mockResolvedValueOnce(page([7]));
        controller.setPrivacy(1);
        await settle();
        expect(controller.getSnapshot()).toMatchObject({ selectedTag: 'work', colors: { work: '#2468ae' } });
        controller.selectTag('personal');
        await settle();
        work.resolve(page([2]));
        await settle();
        expect(controller.getSnapshot()).toMatchObject({ selectedTag: 'personal', page: { items: [{ id: 7 }] } });
    });

    it('preserves a selection made during a catalog read', async () => {
        vi.useFakeTimers();
        const { controller, tagCounts } = library();
        const catalog = deferred<Record<string, number>>();
        tagCounts.mockReturnValueOnce(catalog.promise);
        controller.setPrivacy(1);
        controller.selectTag('just-created');
        catalog.resolve({ work: 4 });
        await settle();
        expect(controller.getSnapshot().selectedTag).toBe('just-created');
    });

    it('searches complete IME input after the debounce and retires pending reads on stop', async () => {
        vi.useFakeTimers();
        const { controller, tagPage } = library();
        controller.setPrivacy(1);
        await settle();
        controller.setIsComposing(true);
        controller.setQuery('ni');
        await vi.advanceTimersByTimeAsync(500);
        expect(tagPage).toHaveBeenCalledTimes(1);
        controller.setQuery('你');
        controller.setIsComposing(false);
        const search = deferred<TagItemsPage>();
        tagPage.mockReturnValueOnce(search.promise);
        await vi.advanceTimersByTimeAsync(299);
        expect(tagPage).toHaveBeenCalledTimes(1);
        await vi.advanceTimersByTimeAsync(1);
        expect(tagPage).toHaveBeenLastCalledWith(expect.anything(), expect.objectContaining({ query: '你' }));
        controller.refresh();
        controller.stop();
        search.resolve(page([5]));
        await vi.advanceTimersByTimeAsync(500);
        expect(controller.getSnapshot().page.items).toEqual([]);
        expect(tagPage).toHaveBeenCalledTimes(2);
    });

    it('drops obsolete catalog and page results on Host or privacy invalidation', async () => {
        vi.useFakeTimers();
        const { controller, tagPage, tagCounts, tagColors, revoke } = library();
        controller.setPrivacy(1);
        await settle();
        const oldPage = deferred<TagItemsPage>();
        const oldCatalog = deferred<Record<string, number>>();
        const oldColors = deferred<Record<string, string>>();
        tagPage.mockReturnValueOnce(oldPage.promise);
        tagCounts.mockReturnValueOnce(oldCatalog.promise).mockResolvedValueOnce({ work: 1 });
        tagColors.mockReturnValueOnce(oldColors.promise).mockResolvedValueOnce({});
        controller.refresh();
        await vi.advanceTimersByTimeAsync(120);
        revoke();
        expect(controller.getSnapshot()).toMatchObject({ tags: [], colors: {}, page: { items: [] } });
        controller.setPrivacy(2);
        await settle();
        oldPage.resolve(page([7]));
        oldCatalog.resolve({ retired: 10 });
        oldColors.resolve({ retired: '#bbbbbb' });
        await settle();
        expect(controller.getSnapshot()).toMatchObject({ tags: [{ name: 'work', count: 1 }], colors: {}, page: { items: [] } });
    });

    it('invalidates an in-flight next page when an item is deleted and avoids duplicate loads', async () => {
        vi.useFakeTimers();
        const { controller, tagPage } = library();
        const next = deferred<TagItemsPage>();
        const first = Array.from({ length: 60 }, (_, i) => i + 1);
        tagPage.mockResolvedValueOnce(page(first, 65, 60)).mockReturnValueOnce(next.promise)
            .mockResolvedValueOnce(page([...first.slice(1), 61, 62, 63, 64, 65]));
        controller.setPrivacy(1);
        await settle();
        const original = controller.getSnapshot().page.items[1];
        controller.loadMore();
        controller.loadMore();
        expect(tagPage).toHaveBeenCalledTimes(2);
        controller.removeItems(new Set([1]));
        expect(controller.getSnapshot().page).toMatchObject({ total: 64, next_offset: 59 });
        expect(controller.getSnapshot().page.items.map(item => item.id)).toEqual(first.slice(1));
        next.resolve(page([61, 62, 63, 64, 65]));
        await vi.advanceTimersByTimeAsync(120);
        expect(tagPage).toHaveBeenCalledTimes(3);
        expect(controller.getSnapshot().page.items.map(item => item.id)).toEqual([...first.slice(1), 61, 62, 63, 64, 65]);
        expect(controller.getSnapshot().page.items[0]).toBe(original);
    });
});

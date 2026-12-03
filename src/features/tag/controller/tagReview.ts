import type { TagBatchSelection } from '../../../shared/desktop/history';
import type { TagSort } from '../types';
import { emptyTagSelection, isTagEntrySelectable, pruneTagSelection, selectAllTagEntries, tagSelectionCount, toggleTagEntry } from '../utils/tagBatchSelection';
import { prepareTagBatchConfirmation } from './tagBatchConfirmation';

type ReviewContext = {
    tag: string | null;
    query: string;
    sort: TagSort;
    revision: number;
    privacyGeneration: number;
    ready: boolean;
    loading: boolean;
    error: boolean;
    total: number;
    deletions: ReadonlySet<number>;
};

export type TagReviewNotice = { kind: 'changed' | 'limit' | 'manual-copy' }
    | { kind: 'deleted'; count: number }
    | { kind: 'failed'; error: unknown };

type ReviewAccess = { isCurrent(): boolean };
export type BulkRevealAccess = ReviewAccess & { allows(id: number): boolean };
type BatchAccess = ReviewAccess & { readonly epoch: number };

type State = {
    managementMode: boolean;
    selection: TagBatchSelection;
    selectionVersion: number;
    selectedCount: number;
    allSelected: boolean;
    canReview: boolean;
    revealAccess: BulkRevealAccess | null;
    revealExcluded: ReadonlySet<number>;
    notice: TagReviewNotice | null;
};

export function createTagReview() {
    let context: ReviewContext | null = null;
    let state: State = {
        managementMode: false, selection: emptyTagSelection(), selectionVersion: 0,
        selectedCount: 0, allSelected: false, canReview: false,
        revealAccess: null, revealExcluded: new Set(), notice: null,
    };
    const subscribers = new Set<() => void>();

    const publish = (patch: Partial<State>) => {
        const next = { ...state, ...patch };
        next.canReview = !!context?.tag && context.ready && !context.loading && !context.error && context.total > 0;
        next.selectedCount = tagSelectionCount(next.selection, context?.total ?? 0);
        next.allSelected = next.selection.mode === 'all' && next.selection.excludedIds.length === 0;
        state = next;
        subscribers.forEach(notify => notify());
    };

    const select = (selection: TagBatchSelection, notice: TagReviewNotice | null = null) => {
        publish({ selection, selectionVersion: state.selectionVersion + 1, notice });
    };

    const clearReveal = () => ({ revealAccess: null, revealExcluded: new Set<number>() });

    return {
        getSnapshot: () => state,
        subscribe(notify: () => void) {
            subscribers.add(notify);
            return () => { subscribers.delete(notify); };
        },
        setContext(next: ReviewContext) {
            const previous = context;
            context = next;
            const queryChanged = previous?.tag !== next.tag || previous?.query !== next.query;
            const viewChanged = queryChanged || previous?.sort !== next.sort;
            const authorityChanged = previous?.privacyGeneration !== next.privacyGeneration || !next.ready;
            const revisionChanged = previous?.revision !== next.revision;
            const freshSelection = viewChanged || authorityChanged || revisionChanged;
            const changedCount = previous?.total !== next.total;
            const hasSelection = state.selection.mode === 'all' || state.selection.ids.length > 0;
            const selection = freshSelection ? emptyTagSelection()
                : previous?.deletions !== next.deletions ? pruneTagSelection(state.selection, next.deletions)
                    : state.selection;
            const selectedSetChanged = (selection.mode === 'selected' ? selection.ids.length : selection.excludedIds.length)
                !== (state.selection.mode === 'selected' ? state.selection.ids.length : state.selection.excludedIds.length);
            publish({
                selection,
                selectionVersion: state.selectionVersion + Number(freshSelection || changedCount || selectedSetChanged),
                notice: queryChanged ? null : freshSelection && hasSelection ? { kind: 'changed' } : state.notice,
                ...(viewChanged || authorityChanged ? clearReveal() : {}),
            });
        },
        toggleManagement() {
            publish({ managementMode: !state.managementMode, selection: emptyTagSelection(),
                selectionVersion: state.selectionVersion + 1, notice: null });
        },
        selectAll() {
            if (!context || !state.managementMode || !state.canReview) return;
            select(state.allSelected ? emptyTagSelection() : selectAllTagEntries(context.query));
        },
        toggleEntry(id: number) {
            if (!state.managementMode || !state.canReview || !isTagEntrySelectable(id)) return;
            try {
                select(toggleTagEntry(state.selection, id));
            } catch {
                publish({ notice: { kind: 'limit' } });
            }
        },
        clearSelection(notice: TagReviewNotice | null = null) { select(emptyTagSelection(), notice); },
        showNotice(notice: TagReviewNotice | null) { publish({ notice }); },
        prepareDelete(hostInstanceId: string | undefined, access: BatchAccess | null) {
            if (!context?.tag || !state.managementMode || !access) return null;
            const version = state.selectionVersion;
            return prepareTagBatchConfirmation(context.tag, state.selection, state.selectedCount, String(version),
                hostInstanceId, { epoch: access.epoch, isCurrent: () => state.selectionVersion === version && access.isCurrent() });
        },
        toggleReveal(capture: () => ReviewAccess | null) {
            if (state.revealAccess) {
                publish(clearReveal());
                return true;
            }
            if (!state.canReview) return false;
            const grant = capture();
            if (!grant?.isCurrent()) return false;
            const access: BulkRevealAccess = {
                isCurrent: () => state.revealAccess === access && grant.isCurrent(),
                allows: id => access.isCurrent() && !state.revealExcluded.has(id),
            };
            publish({ revealAccess: access, revealExcluded: new Set() });
            return true;
        },
        excludeReveal(id: number) {
            if (!state.revealAccess?.isCurrent() || state.revealExcluded.has(id)) return;
            publish({ revealExcluded: new Set(state.revealExcluded).add(id) });
        },
        invalidate(scope: 'all' | 'reveal') {
            if (scope === 'all') {
                if (context) context = { ...context, ready: false };
                const hasSelection = state.selection.mode === 'all' || state.selection.ids.length > 0;
                publish({ ...clearReveal(), selection: emptyTagSelection(), selectionVersion: state.selectionVersion + 1,
                    notice: hasSelection ? { kind: 'changed' } : state.notice });
            } else if (state.revealAccess) publish(clearReveal());
        },
    };
}

import type { desktopHistory, TagBatchAuthority } from '../../../shared/desktop/history';
import type { ClipboardEntry } from '../../../shared/types';
import { isSensitiveEntry } from '../../../shared/lib/privacyRuntime';
import type { TagInfo } from '../types';
import { isTagEntrySelectable, tagEntrySelected } from '../utils/tagBatchSelection';
import type { TagBatchConfirmation } from './tagBatchConfirmation';

export type TagDialog = { kind: 'createTag' }
    | { kind: 'renameTag' | 'removeTag' | 'createItem'; tag: string }
    | TagBatchConfirmation
    | { kind: 'deleteItem'; id: number; hostInstanceId?: string; sensitive: boolean };

type Authority = TagBatchAuthority & { isCurrent(): boolean };
type WritePort = Pick<typeof desktopHistory, 'createTag' | 'renameTag' | 'removeTag' | 'deleteTagWithContents'
    | 'addManual' | 'remove' | 'deleteTagEntries'>;
type Issue = {
    key: 'tag_sensitive_target' | 'tag_sensitive_delete_locked' | 'privacy_action_failed' | 'tag_action_failed';
    detail?: unknown;
};
type State = {
    dialog: TagDialog | null;
    value: string;
    confirmPersistence: boolean;
    busy: boolean;
    issue: Issue | null;
};
type Scope = { view: string; batch: string };
type SubmitContext = Scope & {
    tags: readonly TagInfo[];
    items: readonly ClipboardEntry[];
    protectSensitive: boolean;
    privacyActive: boolean;
};
type Saved = {
    kind: 'saved';
    selectTag?: string | null;
    createdTag?: true;
    removedIds?: number[];
    deletedCount?: number;
};
type Outcome = Saved | { kind: 'selection-changed' | 'retired-write' } | { kind: 'batch-failed'; error: unknown };

export function protectedTag(name: string): boolean {
    return isSensitiveEntry({ tags: [name] });
}

export function createTagDialogs(ports: WritePort, capture: (reveal: boolean) => Authority | null) {
    let state: State = { dialog: null, value: '', confirmPersistence: false, busy: false, issue: null };
    let pending: { dialog: TagDialog; authority: Authority; scope: string; reveal: boolean } | null = null;
    const subscribers = new Set<() => void>();

    const publish = (patch: Partial<State>) => {
        state = { ...state, ...patch };
        subscribers.forEach(notify => notify());
    };
    const retire = () => {
        if (!pending) return;
        pending = null;
        publish({ dialog: null, value: '', confirmPersistence: false, issue: null });
    };
    const issue = (key: Issue['key'], detail?: unknown): undefined => {
        publish({ issue: { key, detail } });
        return undefined;
    };

    return {
        getSnapshot: () => state,
        subscribe(notify: () => void) {
            subscribers.add(notify);
            return () => { subscribers.delete(notify); };
        },
        open(dialog: TagDialog, scope: string, tagSearch: string) {
            if (state.busy) return false;
            const reveal = dialog.kind === 'deleteSelection'
                || (dialog.kind === 'deleteItem' && dialog.sensitive)
                || (dialog.kind === 'removeTag' && protectedTag(dialog.tag));
            const authority = capture(reveal);
            if (!authority?.isCurrent()) return false;
            if (dialog.kind === 'deleteItem' && dialog.hostInstanceId !== authority.expectedHostInstanceId) return false;
            if (dialog.kind === 'deleteSelection' && (dialog.authority.expectedHostInstanceId !== authority.expectedHostInstanceId
                || dialog.authority.expectedPrivacyEpoch !== authority.expectedPrivacyEpoch || !dialog.isCurrent())) return false;
            pending = { dialog, scope, authority, reveal };
            const value = dialog.kind === 'renameTag' ? dialog.tag : dialog.kind === 'createTag' ? tagSearch.trim() : '';
            publish({ dialog, value, confirmPersistence: false, issue: null });
            return true;
        },
        close() { if (!state.busy) retire(); },
        setValue(value: string) { if (pending && !state.busy) publish({ value, issue: null }); },
        confirmPersistence(confirmed: boolean) { if (pending && !state.busy) publish({ confirmPersistence: confirmed }); },
        invalidate(scope: 'all' | 'reveal') { if (scope === 'all' || pending?.reveal) retire(); },
        followScope({ view, batch }: Scope) {
            if (pending && (pending.scope !== view
                || (!state.busy && pending.dialog.kind === 'deleteSelection' && pending.dialog.scope !== batch))) retire();
        },
        async submit(context: SubmitContext): Promise<Outcome | undefined> {
            if (!pending || state.busy) return;
            const action = pending;
            const { dialog, authority } = action;
            const current = () => pending === action && authority.isCurrent();
            if (!current() || action.scope !== context.view
                || (dialog.kind === 'deleteSelection' && (dialog.scope !== context.batch || !dialog.isCurrent()))) {
                retire();
                if (dialog.kind === 'deleteSelection') return { kind: 'selection-changed' };
                return;
            }
            const { value, confirmPersistence } = state;
            const name = value.trim();
            if ((dialog.kind === 'createTag' || dialog.kind === 'renameTag' || dialog.kind === 'createItem') && !name) return;
            if (dialog.kind === 'renameTag' && protectedTag(name)) return issue('tag_sensitive_target');
            const deleteContents = dialog.kind === 'removeTag' && protectedTag(dialog.tag);
            if (deleteContents && context.protectSensitive) return issue('tag_sensitive_delete_locked');
            if (dialog.kind === 'createItem' && context.privacyActive && !confirmPersistence) return issue('privacy_action_failed');

            const args = {
                expectedHostInstanceId: authority.expectedHostInstanceId,
                expectedPrivacyEpoch: authority.expectedPrivacyEpoch,
            };
            publish({ busy: true, issue: null });
            try {
                const outcome: Saved = { kind: 'saved' };
                switch (dialog.kind) {
                    case 'createTag': {
                        const existing = context.tags.find(tag => tag.name.toLocaleLowerCase() === name.toLocaleLowerCase());
                        if (!existing) await ports.createTag(name, args);
                        outcome.selectTag = existing?.name ?? name;
                        outcome.createdTag = true;
                        break;
                    }
                    case 'renameTag':
                        await ports.renameTag(dialog.tag, name, args);
                        outcome.selectTag = name;
                        break;
                    case 'removeTag':
                        if (deleteContents) await ports.deleteTagWithContents(dialog.tag, args);
                        else await ports.removeTag(dialog.tag, args);
                        outcome.selectTag = null;
                        break;
                    case 'createItem':
                        await ports.addManual({
                            content: value, contentType: 'text', tags: [dialog.tag], ...args,
                            confirmPersistence: context.privacyActive && confirmPersistence,
                        });
                        break;
                    case 'deleteSelection':
                        outcome.removedIds = context.items
                            .filter(item => isTagEntrySelectable(item.id) && tagEntrySelected(dialog.selection, item.id))
                            .map(item => item.id);
                        outcome.deletedCount = await ports.deleteTagEntries(dialog.tag, dialog.selection, dialog.authority);
                        break;
                    case 'deleteItem':
                        await ports.remove({ id: dialog.id, ...args });
                        outcome.removedIds = [dialog.id];
                        break;
                }
                if (!current()) {
                    if (pending === action) retire();
                    return { kind: 'retired-write' };
                }
                retire();
                return outcome;
            } catch (error) {
                if (!current()) return;
                if (dialog.kind === 'deleteSelection') {
                    retire();
                    return { kind: 'batch-failed', error };
                }
                issue('tag_action_failed', deleteContents ? error : undefined);
            } finally {
                publish({ busy: false });
            }
        },
    };
}

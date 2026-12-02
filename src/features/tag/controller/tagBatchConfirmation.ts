import type { TagBatchAuthority, TagBatchSelection } from '../../../shared/desktop/history';

type PrivacyAccess = { readonly epoch: number; isCurrent(): boolean };

export interface TagBatchConfirmation {
    readonly kind: 'deleteSelection';
    readonly tag: string;
    readonly selection: TagBatchSelection;
    readonly count: number;
    readonly scope: string;
    readonly authority: TagBatchAuthority;
    isCurrent(): boolean;
}

export function prepareTagBatchConfirmation(
    tag: string, selection: TagBatchSelection, count: number, scope: string,
    hostInstanceId: string | undefined, access: PrivacyAccess | null,
): TagBatchConfirmation | null {
    if (!hostInstanceId || !access?.isCurrent() || count <= 0) return null;
    const snapshot: TagBatchSelection = selection.mode === 'selected'
        ? { mode: 'selected', ids: [...selection.ids] }
        : { mode: 'all', query: selection.query, excludedIds: [...selection.excludedIds] };
    return {
        kind: 'deleteSelection', tag, selection: snapshot, count, scope,
        authority: { expectedHostInstanceId: hostInstanceId, expectedPrivacyEpoch: access.epoch },
        isCurrent: () => access.isCurrent(),
    };
}

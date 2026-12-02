import { describe, expect, it } from 'vitest';
import { prepareTagBatchConfirmation } from './tagBatchConfirmation';

describe('tag batch confirmation', () => {
    it('retains the original query, exclusions, and authority when selection changes', () => {
        const excludedIds = [7];
        let current = true;
        const confirmation = prepareTagBatchConfirmation('Work', { mode: 'all', query: 'needle', excludedIds },
            12, 'original scope', 'original host', { epoch: 4, isCurrent: () => current });
        excludedIds.push(9);
        expect(confirmation?.selection).toEqual({ mode: 'all', query: 'needle', excludedIds: [7] });
        expect(confirmation?.authority).toEqual({ expectedHostInstanceId: 'original host', expectedPrivacyEpoch: 4 });
        expect(confirmation?.scope).toBe('original scope');
        expect(confirmation?.isCurrent()).toBe(true);
        current = false;
        expect(confirmation?.isCurrent()).toBe(false);
    });

    it('requires an identified Host and live privacy access', () => {
        const selection = { mode: 'selected', ids: [7] } as const;
        const input = { mode: selection.mode, ids: [...selection.ids] };
        const access = { epoch: 4, isCurrent: () => true };
        expect(prepareTagBatchConfirmation('Work', input, 1, 'scope', undefined, access)).toBeNull();
        expect(prepareTagBatchConfirmation('Work', input, 1, 'scope', 'host', null)).toBeNull();
        expect(prepareTagBatchConfirmation('Work', input, 1, 'scope', 'host', { ...access, isCurrent: () => false })).toBeNull();
        expect(prepareTagBatchConfirmation('Work', input, 0, 'scope', 'host', access)).toBeNull();
    });
});

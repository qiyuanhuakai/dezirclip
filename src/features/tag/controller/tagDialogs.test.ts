import { describe, expect, it, vi } from 'vitest';
import type { ClipboardEntry } from '../../../shared/types';
import { prepareTagBatchConfirmation } from './tagBatchConfirmation';
import { createTagDialogs } from './tagDialogs';

const scope = { view: 'work:query:time', batch: 'selected-work-query' };
const options = {
    ...scope, tags: [{ name: 'work', count: 1 }], items: [{ id: 9 } as ClipboardEntry],
    privacyActive: false, protectSensitive: true,
};

function setup() {
    let instance = 'first-host';
    let epoch = 3;
    const captured = { expectedHostInstanceId: instance, expectedPrivacyEpoch: epoch };
    const ports = {
        createTag: vi.fn().mockResolvedValue(undefined),
        renameTag: vi.fn().mockResolvedValue(undefined),
        removeTag: vi.fn().mockResolvedValue(undefined),
        deleteTagWithContents: vi.fn().mockResolvedValue(undefined),
        addManual: vi.fn().mockResolvedValue(5),
        remove: vi.fn().mockResolvedValue(undefined),
        deleteTagEntries: vi.fn().mockResolvedValue(1),
    };
    const controller = createTagDialogs(ports, () => {
        const host = instance, privacy = epoch;
        return {
            expectedHostInstanceId: host,
            expectedPrivacyEpoch: privacy,
            isCurrent: () => host === instance && privacy === epoch,
        };
    });
    return { controller, ports, captured, replaceHost: () => { instance = 'new-host'; }, revoke: () => { epoch++; } };
}

describe('tag dialog controller', () => {
    it('selects existing tags without writing and passes the opening authority to mutations', async () => {
        const { controller, ports, captured } = setup();
        expect(controller.open({ kind: 'createTag' }, scope.view, ' WORK ')).toBe(true);
        expect(await controller.submit(options)).toEqual({ kind: 'saved', selectTag: 'work', createdTag: true });
        expect(ports.createTag).not.toHaveBeenCalled();

        expect(controller.open({ kind: 'renameTag', tag: 'work' }, scope.view, '')).toBe(true);
        expect(controller.getSnapshot().value).toBe('work');
        controller.setValue(' edited ');
        expect(await controller.submit(options)).toEqual({ kind: 'saved', selectTag: 'edited' });
        expect(ports.renameTag).toHaveBeenCalledExactlyOnceWith('work', 'edited', captured);

        controller.open({ kind: 'removeTag', tag: 'edited' }, scope.view, '');
        expect(await controller.submit(options)).toEqual({ kind: 'saved', selectTag: null });
        expect(ports.removeTag).toHaveBeenCalledExactlyOnceWith('edited', captured);
    });

    it('does not dispatch a dialog from a replaced Host or a settled view', async () => {
        const { controller, ports, replaceHost } = setup();
        controller.open({ kind: 'renameTag', tag: 'work' }, scope.view, '');
        controller.setValue('retired name');
        replaceHost();
        expect(await controller.submit(options)).toBeUndefined();
        expect(ports.renameTag).not.toHaveBeenCalled();
        expect(controller.getSnapshot().dialog).toBeNull();

        controller.open({ kind: 'createTag' }, scope.view, 'old view');
        controller.followScope({ ...scope, view: 'personal:query:time' });
        await controller.submit({ ...options, view: 'personal:query:time' });
        expect(ports.createTag).not.toHaveBeenCalled();
    });

    it('requires explicit persistence and passes the manual draft unchanged', async () => {
        const { controller, ports, captured } = setup();
        controller.open({ kind: 'createItem', tag: 'work' }, scope.view, '');
        controller.setValue('  keep spaces  ');
        await controller.submit({ ...options, privacyActive: true });
        expect(ports.addManual).not.toHaveBeenCalled();
        expect(controller.getSnapshot().issue?.key).toBe('privacy_action_failed');
        controller.confirmPersistence(true);
        expect(await controller.submit({ ...options, privacyActive: true })).toEqual({ kind: 'saved' });
        expect(ports.addManual).toHaveBeenCalledExactlyOnceWith({
            content: '  keep spaces  ', contentType: 'text', tags: ['work'], ...captured, confirmPersistence: true,
        });
    });

    it('leaves ordinary dialogs open on reveal-only revocation and refuses retired entries', async () => {
        const { controller, ports } = setup();
        expect(controller.open({ kind: 'deleteItem', id: 9, hostInstanceId: 'retired', sensitive: false }, scope.view, '')).toBe(false);
        controller.open({ kind: 'deleteItem', id: 9, hostInstanceId: 'first-host', sensitive: true }, scope.view, '');
        controller.invalidate('reveal');
        expect(controller.getSnapshot().dialog).toBeNull();
        expect(ports.remove).not.toHaveBeenCalled();
        controller.open({ kind: 'deleteItem', id: 9, hostInstanceId: 'first-host', sensitive: false }, scope.view, '');
        controller.invalidate('reveal');
        expect(await controller.submit(options)).toEqual({ kind: 'saved', removedIds: [9] });
    });

    it('rejects an outdated batch and preserves the already confirmed identities', async () => {
        const { controller, ports, captured } = setup();
        const confirmation = prepareTagBatchConfirmation('work', { mode: 'all', query: 'query', excludedIds: [] }, 1,
            scope.batch, captured.expectedHostInstanceId, { epoch: captured.expectedPrivacyEpoch, isCurrent: () => true });
        if (!confirmation) throw new Error('Missing confirmation fixture');
        controller.open(confirmation, scope.view, '');
        expect(await controller.submit({ ...options, batch: 'new revision' })).toEqual({ kind: 'selection-changed' });
        expect(ports.deleteTagEntries).not.toHaveBeenCalled();

        controller.open(confirmation, scope.view, '');
        expect(await controller.submit(options)).toEqual({ kind: 'saved', removedIds: [9], deletedCount: 1 });
        expect(ports.deleteTagEntries).toHaveBeenCalledExactlyOnceWith('work', confirmation.selection, captured);
    });

    it('dispatches once and returns no old selection or removed IDs after a privacy change', async () => {
        const { controller, ports, revoke } = setup();
        let finish!: () => void;
        ports.addManual.mockReturnValueOnce(new Promise<void>(resolve => { finish = resolve; }));
        controller.open({ kind: 'createItem', tag: 'work' }, scope.view, '');
        controller.setValue('draft');
        const write = controller.submit(options);
        expect(await controller.submit(options)).toBeUndefined();
        revoke();
        controller.invalidate('all');
        finish();
        expect(await write).toEqual({ kind: 'retired-write' });
        expect(ports.addManual).toHaveBeenCalledTimes(1);
        expect(controller.getSnapshot()).toMatchObject({ dialog: null, value: '', busy: false });
    });
});

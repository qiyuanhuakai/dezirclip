import { describe, expect, it } from 'vitest';
import { createTagReview } from './tagReview';

const context = {
    tag: 'work', query: 'search', sort: 'time' as const, revision: 1, privacyGeneration: 2,
    ready: true, loading: false, error: false, total: 120, deletions: new Set<number>(),
};

function review() {
    const controller = createTagReview();
    controller.setContext(context);
    return controller;
}

describe('tag review controller', () => {
    it('keeps matching results selected while revealing entries and hiding an individual result', () => {
        const controller = review();
        controller.toggleManagement();
        controller.selectAll();
        controller.toggleEntry(6);
        expect(controller.toggleReveal(() => ({ isCurrent: () => true }))).toBe(true);
        const { revealAccess } = controller.getSnapshot();
        expect(revealAccess?.allows(6)).toBe(true);
        controller.excludeReveal(6);
        expect(revealAccess?.allows(6)).toBe(false);
        expect(revealAccess?.allows(8)).toBe(true);
        expect(controller.getSnapshot()).toMatchObject({
            managementMode: true, selectedCount: 119, selection: { mode: 'all', query: 'search', excludedIds: [6] },
        });
        controller.toggleManagement();
        expect(controller.getSnapshot().selectedCount).toBe(0);
        expect(revealAccess?.allows(8)).toBe(true);
        controller.toggleReveal(() => null);
        expect(revealAccess?.allows(8)).toBe(false);
    });

    it('expires the old reveal when turning it back on and when selection scope changes', () => {
        const controller = review();
        controller.toggleReveal(() => ({ isCurrent: () => true }));
        const old = controller.getSnapshot().revealAccess;
        controller.toggleReveal(() => null);
        controller.toggleReveal(() => ({ isCurrent: () => true }));
        const reopened = controller.getSnapshot().revealAccess;
        expect(old?.isCurrent()).toBe(false);
        expect(reopened?.isCurrent()).toBe(true);
        controller.setContext({ ...context, revision: 2 });
        expect(reopened?.isCurrent()).toBe(true);
        controller.setContext({ ...context, revision: 2, query: 'other search' });
        expect(reopened?.isCurrent()).toBe(false);
        expect(controller.getSnapshot().revealAccess).toBeNull();
    });

    it('retires delete confirmations when the selection or observed history changes', () => {
        const controller = review();
        controller.toggleManagement();
        controller.selectAll();
        const access = { epoch: 5, isCurrent: () => true };
        const first = controller.prepareDelete('original-host', access);
        expect(first).toMatchObject({
            tag: 'work', count: 120, selection: { mode: 'all', query: 'search', excludedIds: [] },
            authority: { expectedHostInstanceId: 'original-host', expectedPrivacyEpoch: 5 },
        });
        controller.toggleEntry(8);
        expect(first?.isCurrent()).toBe(false);
        expect(first?.selection).toEqual({ mode: 'all', query: 'search', excludedIds: [] });
        const second = controller.prepareDelete('original-host', access);
        controller.setContext({ ...context, total: 119, deletions: new Set([8]) });
        expect(second?.isCurrent()).toBe(false);
        expect(controller.getSnapshot().selectedCount).toBe(119);
        controller.setContext({ ...context, total: 119, revision: 2 });
        expect(controller.getSnapshot()).toMatchObject({ notice: { kind: 'changed' }, selectedCount: 0 });
    });

    it('revokes disclosure immediately and never selects session-only ids', () => {
        const controller = review();
        controller.toggleManagement();
        controller.toggleEntry(-1);
        expect(controller.getSnapshot().selectedCount).toBe(0);
        controller.toggleEntry(8);
        let allowed = true;
        controller.toggleReveal(() => ({ isCurrent: () => allowed }));
        const reveal = controller.getSnapshot().revealAccess;
        allowed = false;
        expect(reveal?.allows(8)).toBe(false);
        controller.invalidate('reveal');
        expect(controller.getSnapshot().selectedCount).toBe(1);
        controller.invalidate('all');
        expect(controller.getSnapshot()).toMatchObject({ canReview: false, selectedCount: 0, revealAccess: null });
        expect(controller.toggleReveal(() => ({ isCurrent: () => true }))).toBe(false);
    });
});

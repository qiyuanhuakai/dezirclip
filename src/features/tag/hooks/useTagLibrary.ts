import { useEffect, useState, useSyncExternalStore } from 'react';
import { listen } from '@tauri-apps/api/event';
import { desktopHistory } from '../../../shared/desktop/history';
import { usePrivacySession } from '../../../shared/hooks/usePrivacySession';
import { beginPrivacyAccess, privacyListGeneration, subscribePrivacyInvalidation } from '../../../shared/lib/privacySession';
import { createTagLibrary } from '../controller/tagLibrary';

export function useTagLibrary() {
    const privacy = usePrivacySession();
    const generation = privacy.phase === 'ready' ? privacyListGeneration() : null;
    const [controller] = useState(() => createTagLibrary({
        tagPage: desktopHistory.tagPage, tagCounts: desktopHistory.tagCounts, tagColors: desktopHistory.tagColors,
        listAccess: () => beginPrivacyAccess('list'),
    }));
    const { page, ...state } = useSyncExternalStore(controller.subscribe, controller.getSnapshot);

    useEffect(() => {
        controller.start();
        let stopped = false;
        const unlisten = ['clipboard-changed', 'clipboard-captured', 'clipboard-updated', 'tag-colors-updated'].map(event =>
            listen<{ removedIds?: number[] } | undefined>(event, message => {
                if (stopped) return;
                if (event === 'tag-colors-updated') { controller.refreshMetadata(); return; }
                const ids = message.payload?.removedIds;
                if (event === 'clipboard-changed' && Array.isArray(ids) && ids.length > 0 && ids.every(Number.isSafeInteger)) {
                    controller.removeItems(new Set(ids));
                } else controller.refresh();
            }));
        // Handle a failed subscription immediately, even if the page stays open.
        unlisten.forEach(subscription => { void subscription.catch(console.error); });
        const unsubscribe = subscribePrivacyInvalidation(scope => {
            if (scope === 'all') controller.setPrivacy(null);
        });
        return () => {
            stopped = true;
            unsubscribe();
            controller.stop();
            unlisten.forEach(subscription => { void subscription.then(stop => stop(), () => {}).catch(console.error); });
        };
    }, [controller]);

    useEffect(() => { controller.setPrivacy(generation); }, [controller, generation]);

    const { selectTag, setQuery, setIsComposing, setSortBy, loadMore, refresh, refreshMetadata, removeItems } = controller;
    return {
        ...state, items: page.items, total: page.total, hasMore: page.has_more,
        selectTag, setQuery, setIsComposing, setSortBy, loadMore, refresh, refreshMetadata, removeItems,
    };
}

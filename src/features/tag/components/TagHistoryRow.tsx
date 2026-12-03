import { qrTarget, type QrTarget } from "../../clipboard/controller/qrPreview";
import { TagHistoryEntry } from "@deziro/ui-react/components/TagToolbar";
import { useCallback, useEffect, useRef, useState, type MouseEvent } from 'react';
import { desktopHistory } from '../../../shared/desktop/history';
import { copyHistorySelection, transferWaylandHistorySelection } from '../../../shared/lib/copyHistorySelection';
import ClipboardItem, { hideCompactPreviewGlobal } from '../../clipboard/components/ClipboardItem';
import type { ClipboardEntry, Locale } from '../../../shared/types';
import { beginPrivacyAccess, forgetPrivacyReveal, getPrivacyEntry, getPrivacyViewState, invokePrivacyBound, refreshPrivacyAfterConfirmation, registerPrivacyReveal, subscribePrivacyInvalidation } from '../../../shared/lib/privacySession';
import { concealSensitiveEntry, isSensitiveEntry } from '../../../shared/lib/privacyRuntime';
import { clearRichTextSnapshots } from '../../../shared/lib/richTextSnapshot';
import type { usePlatformCapabilities } from '../../../shared/hooks/usePlatformCapabilities';
import { schedulePreview } from '../../../shared/lib/previewQueue';
import { ask } from '../../../shared/desktop/dialog';
import { capturePrivacyMetadataIntent, needsMetadataPersistenceConfirmation, privacyMetadataWriteArgs } from '../../../shared/lib/privacyMetadataIntent';
import type { PrivacyMetadataIntent } from '../../../shared/lib/privacyMetadataIntent';
import { matchesEntryIdentity } from '../../../shared/lib/historyIdentity';
import { projectHistoryPreview, shouldLoadHistoryPreview, type HistoryPreviewContent, type HistoryPreviewPhase } from '../../../shared/lib/historyPreview';
import { usePrivacySession } from '../../../shared/hooks/usePrivacySession';
import type { BulkRevealAccess } from '../controller/tagReview';
import { isTagEntrySelectable } from '../utils/tagBatchSelection';

interface TagHistoryRowProps {
    item: ClipboardEntry;
    index: number;
    selected: boolean;
    compactMode: boolean;
    isWindowPinned: boolean;
    richTextSnapshotPreview: boolean;
    theme: string;
    language: Locale;
    t: (key: string) => string;
    tagColors: Record<string, string>;
    capabilities: ReturnType<typeof usePlatformCapabilities>;
    onSelect: (id: number) => void;
    onEdit: (item: ClipboardEntry, revealedDetail?: ClipboardEntry) => void;
    onDelete: (item: ClipboardEntry) => void;
    onQRCode: (target: QrTarget) => void;
    onError: () => void;
    onRevealAction: () => void;
    onChanged: () => void;
    onManualCopy: () => void;
    managementMode?: boolean;
    selectedForDeletion?: boolean;
    onToggleSelection?: (id: number) => void;
    bulkReveal?: BulkRevealAccess | null;
    onExcludeBulkReveal?: (id: number) => void;
}

export function TagHistoryRow({ item, index, selected, compactMode, isWindowPinned,
    richTextSnapshotPreview, theme, language, t, tagColors, capabilities, onSelect, onEdit, onDelete, onQRCode, onError, onRevealAction, onChanged, onManualCopy,
    managementMode = false, selectedForDeletion = false, onToggleSelection, bulkReveal = null, onExcludeBulkReveal }: TagHistoryRowProps) {
    const revealAll = bulkReveal?.isCurrent() === true;
    const bulkAllowed = bulkReveal?.allows(item.id) === true;
    const [detailState, setDetailState] = useState<{ source: ClipboardEntry; value: ClipboardEntry; bulkReveal: BulkRevealAccess | null } | null>(null);
    const mayShowDetail = revealAll || (!bulkReveal && !managementMode);
    const detail = mayShowDetail && detailState?.source === item && detailState.bulkReveal === bulkReveal ? detailState.value : null;
    const setDetail = (value: ClipboardEntry | null) => setDetailState(value ? { source: item, value, bulkReveal } : null);
    const privacy = usePrivacySession();
    const [resourceState, setResourceState] = useState<{ source: ClipboardEntry; epoch: number; phase: HistoryPreviewPhase; value: HistoryPreviewContent | null } | null>(null);
    const resource = privacy.phase === 'ready' && resourceState?.source === item && resourceState.epoch === privacy.snapshot?.privacy_epoch ? resourceState : null;
    const resourcePreview = resource?.phase === 'ready' ? resource.value : null;
    const needsResource = shouldLoadHistoryPreview(item, compactMode);
    const [editingTags, setEditingTags] = useState(false);
    const [tagInput, setTagInput] = useState('');
    const [tagBusy, setTagBusy] = useState(false);
    const fullItem = useRef<Promise<ClipboardEntry> | null>(null);
    const mounted = useRef(false);
    const detailGeneration = useRef(0);
    const pendingReveal = useRef<number | null>(null);
    const [revealPending, setRevealPending] = useState(false);
    const currentItem = useRef(item);
    currentItem.current = item;
    const managing = useRef(managementMode);
    const sensitive = isSensitiveEntry(item);
    managing.current = managementMode;

    const loadFullItem = useCallback((bulk: BulkRevealAccess | null = null) => {
        if (!fullItem.current) {
            const generation = detailGeneration.current;
            const requestedItem = currentItem.current;
            const access = beginPrivacyAccess();
            if (!access) return Promise.reject(new Error('PrivacyStateUnavailable'));
            const read = sensitive ? getPrivacyEntry(item.id, item.host_instance_id, () => mounted.current && access.isCurrent()
                && (!bulk || bulk.allows(item.id))
                && detailGeneration.current === generation && currentItem.current === requestedItem)
                : invokePrivacyBound<ClipboardEntry>('get_privacy_entry', { id: item.id, expectedHostInstanceId: item.host_instance_id, expectedEpoch: access.epoch, reveal: false });
            const request: Promise<ClipboardEntry> = read.then(value => {
                if (fullItem.current === request) fullItem.current = null;
                if (!mounted.current || !access.isCurrent() || detailGeneration.current !== generation || currentItem.current !== requestedItem
                    || !matchesEntryIdentity(value, item.id, item.host_instance_id)) throw new Error('PrivacyReadSuperseded');
                return value;
            }, error => {
                if (fullItem.current === request) fullItem.current = null;
                throw error;
            });
            fullItem.current = request;
        }
        return fullItem.current;
    }, [item.id, item.host_instance_id, sensitive]);

    useEffect(() => {
        mounted.current = true;
        return () => { mounted.current = false; detailGeneration.current += 1; fullItem.current = null; forgetPrivacyReveal(currentItem.current); };
    }, []);
    useEffect(() => () => forgetPrivacyReveal(item), [item]);
    useEffect(() => subscribePrivacyInvalidation(scope => {
        if (scope === 'reveal' && !isSensitiveEntry(currentItem.current)) return;
        detailGeneration.current += 1;
        pendingReveal.current = null;
        setRevealPending(false);
        fullItem.current = null;
        setDetail(null);
        setTagInput('');
        setEditingTags(false);
        if (scope !== 'reveal') setResourceState(null);
    }), []);

    useEffect(() => {
        if (managementMode) { setEditingTags(false); setTagInput(''); }
        if (revealAll) return;
        detailGeneration.current += 1;
        pendingReveal.current = null;
        setRevealPending(false);
        fullItem.current = null;
        forgetPrivacyReveal(currentItem.current);
        setDetail(null);
    }, [managementMode, revealAll]);

    useEffect(() => {
        detailGeneration.current += 1;
        pendingReveal.current = null;
        setRevealPending(false);
        fullItem.current = null;
        setDetail(null);
    }, [item, compactMode, loadFullItem, onError, sensitive]);

    useEffect(() => {
        let disposed = false;
        const epoch = privacy.snapshot?.privacy_epoch;
        if (!needsResource) { setResourceState(null); return; }
        if (privacy.phase !== 'ready' || epoch === undefined) return;
        if (resourceState?.source === item && resourceState.epoch === epoch && resourceState.phase === 'ready') return;
        const access = beginPrivacyAccess("list");
        const controller = new AbortController();
        if (access) {
            setResourceState({ source: item, epoch, phase: 'loading', value: null });
            void schedulePreview(controller.signal, () => invokePrivacyBound<ClipboardEntry>('get_history_resource_preview', { id: item.id, expectedHostInstanceId: item.host_instance_id, expectedEpoch: access.epoch, maxDimension: 480 }))
                .then(value => {
                    if (disposed || !mounted.current || !access.isCurrent() || currentItem.current !== item) return;
                    if (!matchesEntryIdentity(value, item.id, item.host_instance_id) || isSensitiveEntry(value)) throw new Error('PrivacyReadSuperseded');
                    setResourceState({ source: item, epoch, phase: 'ready', value: projectHistoryPreview(value) });
                }).catch(() => {
                    if (!disposed && mounted.current && access.isCurrent() && currentItem.current === item) {
                        setResourceState({ source: item, epoch, phase: 'error', value: null });
                    }
                });
        }
        return () => { disposed = true; controller.abort(); };
    }, [item, needsResource, privacy.phase, privacy.snapshot?.privacy_epoch, privacy.generation]);

    useEffect(() => {
        if (!sensitive) return;
        let disposed = false;
        const generation = ++detailGeneration.current;
        fullItem.current = null;
        pendingReveal.current = null;
        setRevealPending(false);
        forgetPrivacyReveal(item);
        setDetail(null);
        if (bulkReveal && bulkAllowed) {
            const access = beginPrivacyAccess();
            if (access) {
                pendingReveal.current = generation;
                setRevealPending(true);
                void loadFullItem(bulkReveal).then(next => {
                    if (disposed || !mounted.current || !access.isCurrent() || !bulkReveal.allows(item.id) || currentItem.current !== item
                        || detailGeneration.current !== generation) return;
                    registerPrivacyReveal(item);
                    setDetail(next);
                }).catch(() => {
                    if (!disposed && mounted.current && access.isCurrent() && bulkReveal.allows(item.id) && detailGeneration.current === generation) onError();
                }).finally(() => {
                    if (mounted.current && pendingReveal.current === generation) { pendingReveal.current = null; setRevealPending(false); }
                });
            }
        }
        return () => { disposed = true; };
    }, [bulkReveal, bulkAllowed, compactMode, item, sensitive, loadFullItem, onError]);

    const copy = (pasteWithFormat = false, pasteImageAsBase64 = false) => {
        if (managing.current) return;
        if (!capabilities.report || (capabilities.report.write.availability.status !== 'available' && !capabilities.foregroundClipboard)) {
            onError();
            return;
        }
        const access = beginPrivacyAccess();
        if (!access || (sensitive && !detail)) { onError(); return; }
        const request = { id: item.id, expectedHostInstanceId: item.host_instance_id, content: '', contentType: item.content_type,
            paste: true, deleteAfterUse: false, pasteWithFormat, pasteImageAsBase64,
            expectedPrivacyEpoch: sensitive ? access.epoch : undefined, foreground: capabilities.foregroundClipboard };
        if (capabilities.report.native_wayland) {
            const isCurrent = () => mounted.current && !managing.current && access.isCurrent()
                && matchesEntryIdentity(currentItem.current, item.id, item.host_instance_id);
            void transferWaylandHistorySelection(request, t, access.epoch, isCurrent)
                .then(outcome => { if (outcome === 'copied' && isCurrent()) onManualCopy(); })
                .catch(onError);
            return;
        }
        void copyHistorySelection(request, t).then(() => onChanged()).catch(onError);
    };
    const authorizeMetadata = async (persists: boolean, original?: PrivacyMetadataIntent) => {
        const intent = original ?? capturePrivacyMetadataIntent(getPrivacyViewState());
        if (!intent) throw new Error('PrivacyStateUnavailable');
        let confirmed = false;
        if (needsMetadataPersistenceConfirmation(intent, item.id, persists)) {
            confirmed = await ask(t('privacy_metadata_persist_confirm'), { title: t('privacy_metadata_persist_title'), kind: 'warning' });
            await refreshPrivacyAfterConfirmation(confirmed ? intent.epoch : undefined);
            if (!confirmed) return null;
        }
        if (managing.current || !matchesEntryIdentity(currentItem.current, item.id, item.host_instance_id)) throw new Error('PrivacyMetadataSuperseded');
        return privacyMetadataWriteArgs(intent, getPrivacyViewState(), confirmed);
    };
    const changeTags = async (tags: string[], intent?: PrivacyMetadataIntent) => {
        if (tagBusy || managing.current) return;
        setTagBusy(true);
        try {
            const authorization = await authorizeMetadata(true, intent);
            if (!authorization) return;
            await desktopHistory.updateTags({ id: item.id, expectedHostInstanceId: item.host_instance_id, tags, ...authorization });
            if (mounted.current) { setTagInput(''); setEditingTags(false); onChanged(); }
        } catch { if (mounted.current) onError(); }
        finally { if (mounted.current) setTagBusy(false); }
    };
    const rendered = detail ? { ...detail, tags: item.tags, is_pinned: item.is_pinned } : sensitive ? concealSensitiveEntry(item) : item;
    const toggleReveal = (event: MouseEvent) => {
        event.stopPropagation();
        if (managing.current) return;
        onRevealAction();
        const hiding = !!detail || pendingReveal.current !== null;
        const generation = ++detailGeneration.current;
        fullItem.current = null;
        pendingReveal.current = null;
        setRevealPending(false);
        if (hiding) {
            if (revealAll) onExcludeBulkReveal?.(item.id);
            forgetPrivacyReveal(item);
            clearRichTextSnapshots(); void hideCompactPreviewGlobal(); setDetail(null);
            return;
        }
        const access = beginPrivacyAccess();
        if (access) {
            pendingReveal.current = generation;
            setRevealPending(true);
            void loadFullItem().then(next => {
                if (mounted.current && access.isCurrent() && currentItem.current === item && detailGeneration.current === generation && !managing.current) {
                    registerPrivacyReveal(item);
                    setDetail(next);
                }
            }).catch(() => { if (mounted.current && access.isCurrent() && detailGeneration.current === generation && !managing.current) onError(); })
                .finally(() => {
                    if (mounted.current && pendingReveal.current === generation) { pendingReveal.current = null; setRevealPending(false); }
                });
        }
    };

    return <TagHistoryEntry data-entry-index={index} data-entry-id={item.id}
        aria-label={rendered.preview.slice(0, 100)}
        selection={managementMode && isTagEntrySelectable(item.id) ? {
            checked: selectedForDeletion,
            label: `${t('tag_select_entry')}: ${rendered.preview.slice(0, 80)}`,
            onToggle: () => onToggleSelection?.(item.id),
        } : undefined}
        onKeyDown={event => {
            if (event.target !== event.currentTarget) return;
            if (event.key === 'Enter') { event.preventDefault(); copy(); }
            if (event.key === 'Delete') { event.preventDefault(); onDelete(item); }
        }}>
        <ClipboardItem key={managementMode ? 'selection' : 'content'} item={rendered} isSelected={managementMode ? selectedForDeletion : selected} windowPinned={isWindowPinned}
            isSensitiveHidden={sensitive && !detail} isRevealed={revealPending || !!detail} isEditingTags={editingTags}
            previewState={needsResource ? resource?.phase ?? 'loading' : undefined}
            previewContent={resourcePreview ?? undefined}
            tagInput={tagInput} theme={theme} language={language} t={t} tagColors={tagColors}
            compactMode={compactMode} richTextSnapshotPreview={richTextSnapshotPreview} hideActions={managementMode} disableLayout
            onSelect={() => { if (!managing.current) onSelect(item.id); }} onCopy={copy}
            onToggleReveal={toggleReveal}
            onOpen={event => {
                event.stopPropagation(); const access = beginPrivacyAccess();
                if (!access || (sensitive && !detail)) { onError(); return; }
                if (!managing.current) void desktopHistory.open({ id: item.id, expectedHostInstanceId: item.host_instance_id, content: '', contentType: item.content_type,
                    expectedPrivacyEpoch: sensitive ? access.epoch : undefined }).catch(onError);
            }}
            onTogglePin={async (event, intent) => {
                event.stopPropagation();
                if (managing.current) return;
                try {
                    const authorization = await authorizeMetadata(!item.is_pinned, intent);
                    if (!authorization) return;
                    await desktopHistory.pin({ id: item.id, expectedHostInstanceId: item.host_instance_id, isPinned: !item.is_pinned, ...authorization });
                    if (mounted.current) onChanged();
                } catch { if (mounted.current) onError(); }
            }}
            onDelete={event => { event.stopPropagation(); if (!managing.current) onDelete(item); }}
            onToggleTagEditor={event => { event.stopPropagation(); if (!tagBusy && !managing.current) setEditingTags(current => !current); }}
            onTagInput={setTagInput}
            onTagAdd={intent => {
                const next = tagInput.trim();
                if (next && !item.tags.includes(next)) return changeTags([...item.tags, next], intent);
            }}
            onTagDelete={(tag, intent) => changeTags(item.tags.filter(current => current !== tag), intent)}
            loadFullItem={loadFullItem} onEdit={() => {
                if (managing.current) return;
                if (!beginPrivacyAccess() || (sensitive && !detail)) { onError(); return; }
                onEdit(item, detail ?? undefined);
            }}
            onQRCode={() => {
                if (managing.current) return;
                const target = qrTarget(item, !!detail, beginPrivacyAccess);
                if (target) onQRCode(target);
                else onError();
            }}
            onTransformItemError={onError} />
    </TagHistoryEntry>;
}

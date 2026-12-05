import { useHistoryRowContent } from "../../clipboard/hooks/useHistoryRowContent";
import { createTagRowMetadata } from "../controller/tagRowMetadata";
import { qrTarget, type QrTarget } from "../../clipboard/controller/qrPreview";
import { SelectableRow } from "@deziro/ui-react/patterns";
import { useEffect, useRef, useState, type MouseEvent, useSyncExternalStore } from "react";
import { desktopHistory } from '../../../shared/desktop/history';
import { copyHistorySelection, transferWaylandHistorySelection } from '../../../shared/lib/copyHistorySelection';
import ClipboardItem, { hideCompactPreviewGlobal } from '../../clipboard/components/ClipboardItem';
import type { ClipboardEntry, Locale } from '../../../shared/types';
import { beginPrivacyAccess, getPrivacyViewState, refreshPrivacyAfterConfirmation, subscribePrivacyInvalidation } from '../../../shared/lib/privacySession';
import { concealSensitiveEntry, isSensitiveEntry } from '../../../shared/lib/privacyRuntime';
import { clearRichTextSnapshots } from '../../../shared/lib/richTextSnapshot';
import type { usePlatformCapabilities } from '../../../shared/hooks/usePlatformCapabilities';
import { ask } from '../../../shared/desktop/dialog';
import { capturePrivacyMetadataIntent, needsMetadataPersistenceConfirmation, privacyMetadataWriteArgs } from '../../../shared/lib/privacyMetadataIntent';
import type { PrivacyMetadataIntent } from '../../../shared/lib/privacyMetadataIntent';
import { matchesEntryIdentity } from '../../../shared/lib/historyIdentity';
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
    const { detail: revealed, revealPending, needsResource, resource, loadFullItem, reveal, conceal } =
        useHistoryRowContent(item, compactMode, bulkReveal);
    const mayShowDetail = revealAll || (!bulkReveal && !managementMode);
    const detail = mayShowDetail ? revealed : null;
    const resourcePreview = resource?.phase === 'ready' ? resource.value : null;
    const [editingTags, setEditingTags] = useState(false);
    const [tagInput, setTagInput] = useState('');
    const [rowMetadata] = useState(createTagRowMetadata);
    const tagBusy = useSyncExternalStore(rowMetadata.subscribe, rowMetadata.getTagsBusy);
    const mounted = useRef(false);
    const currentItem = useRef(item);
    currentItem.current = item;
    const managing = useRef(managementMode);
    managing.current = managementMode;
    const sensitive = isSensitiveEntry(item);

    useEffect(() => {
        mounted.current = true;
        return () => { mounted.current = false; rowMetadata.retire(); };
    }, [rowMetadata]);
    useEffect(() => subscribePrivacyInvalidation(scope => {
        if (scope === 'reveal' && !isSensitiveEntry(currentItem.current)) return;
        setTagInput('');
        setEditingTags(false);
    }), []);
    useEffect(() => {
        if (managementMode) { setEditingTags(false); setTagInput(''); }
        if (!revealAll) conceal();
    }, [conceal, managementMode, revealAll]);
    useEffect(() => {
        if (!sensitive) return;
        conceal();
        if (!bulkReveal || !bulkAllowed) return;
        return reveal({ canReveal: () => bulkReveal.allows(item.id), failed: onError });
    }, [bulkReveal, bulkAllowed, compactMode, conceal, item, onError, reveal, sensitive]);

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
    const metadataPorts = {
        isCurrent: () => mounted.current && !managing.current
            && matchesEntryIdentity(currentItem.current, item.id, item.host_instance_id),
        capture: () => capturePrivacyMetadataIntent(getPrivacyViewState()),
        needsConfirmation: needsMetadataPersistenceConfirmation,
        confirm: () => ask(t('privacy_metadata_persist_confirm'), { title: t('privacy_metadata_persist_title'), kind: 'warning' }),
        refresh: refreshPrivacyAfterConfirmation,
        authorize: (original: PrivacyMetadataIntent, confirmed: boolean) =>
            privacyMetadataWriteArgs(original, getPrivacyViewState(), confirmed),
        failed: onError,
    };
    const changeTags = (tags: string[], intent?: PrivacyMetadataIntent) => {
        void rowMetadata.change({ kind: "tags", entryId: item.id, persists: true, intent }, {
            ...metadataPorts,
            write: authorization => desktopHistory.updateTags({ id: item.id, expectedHostInstanceId: item.host_instance_id, tags, ...authorization }),
            applied() { setTagInput(''); setEditingTags(false); onChanged(); },
        });
    };
    const rendered = detail ? { ...detail, tags: item.tags, is_pinned: item.is_pinned } : sensitive ? concealSensitiveEntry(item) : item;
    const toggleReveal = (event: MouseEvent) => {
        event.stopPropagation();
        if (managing.current) return;
        onRevealAction();
        if (detail || revealPending) {
            if (revealAll) onExcludeBulkReveal?.(item.id);
            conceal();
            clearRichTextSnapshots();
            void hideCompactPreviewGlobal();
            return;
        }
        reveal({ canReveal: () => !managing.current, failed: onError });
    };

    return <SelectableRow className="tag-history-row" classNames={{
        selecting: "tag-history-row--managing", checkbox: "tag-history-selection", content: "tag-history-row-content",
    }} data-entry-index={index} data-entry-id={item.id}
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
            onTogglePin={(event, intent) => {
                event.stopPropagation();
                const isPinned = !item.is_pinned;
                void rowMetadata.change({ kind: "pin", entryId: item.id, persists: isPinned, intent }, {
                    ...metadataPorts,
                    write: authorization => desktopHistory.pin({ id: item.id, expectedHostInstanceId: item.host_instance_id, isPinned, ...authorization }),
                    applied: onChanged,
                });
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
    </SelectableRow>;
}

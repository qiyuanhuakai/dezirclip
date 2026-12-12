import { lazy, Suspense, useCallback, useEffect, useId, useLayoutEffect, useMemo, useRef, useState, useSyncExternalStore, type KeyboardEvent } from 'react';
import { desktopHistory } from '../../../shared/desktop/history';
import { emit } from '@tauri-apps/api/event';
import { Virtuoso, type VirtuosoHandle } from 'react-virtuoso';
import { ArrowDownWideNarrow, Check, ChevronDown, ChevronLeft, ChevronRight, Edit2, Eye, EyeOff, List, ListChecks, ListCollapse, LoaderCircle, MoreHorizontal, Plus, Search, Tag, Trash2, X } from 'lucide-react';
import type { ClipboardEntry, Locale } from '../../../shared/types';
import { errorMessage } from '../../../shared/lib/errorMessage';
import { requestMainEditorFocus } from '../../../shared/lib/focus';
import { beginPrivacyAccess, getMainSettingsInstance, subscribePrivacyInvalidation } from '../../../shared/lib/privacySession';
import { isSensitiveEntry } from '../../../shared/lib/privacyRuntime';
import { usePlatformCapabilities } from '../../../shared/hooks/usePlatformCapabilities';
import { usePrivacySession } from '../../../shared/hooks/usePrivacySession';
import { useTagLibrary } from '../hooks/useTagLibrary';
import { AnchoredMenu, Button, Field, SearchInput, type MenuOption } from "@deziro/ui-react/controls";
import { OverlayHost, ThemeRoot, type ResolvedTheme } from "@deziro/ui-react/theme";
import { isBuiltinTheme } from "../../../shared/lib/themePackage";
import { DialogActions } from "@deziro/ui-react/dialog";
import { EditorDialog, scopedEditorActionClasses } from "../../../shared/components/EditorDialog";
import { confirmationActionClasses } from "../../../shared/components/confirmationActionClasses";
import { TagHistoryRow } from './TagHistoryRow';
import { useSettingsLayout } from '../../settings/hooks/useSettingsLayout';
import { isTagEntrySelectable, MAX_TAG_BATCH_IDS, tagEntrySelected } from '../utils/tagBatchSelection';
import { createTagReview, type TagReviewNotice } from '../controller/tagReview';
import { createTagDialogs, protectedTag, type TagDialog as TagDialogIntent } from '../controller/tagDialogs';
import { matchesTagName } from '../../../shared/lib/tagQuery';
import { hideCompactPreviewGlobal } from '../../clipboard/components/ClipboardItem';
import { clearRichTextSnapshots } from '../../../shared/lib/richTextSnapshot';
import { useDebounce } from '../../../shared/hooks/useDebounce';
import type { QrTarget } from '../../clipboard/controller/qrPreview';
import EntryEditDialog from '../../clipboard/components/EntryEditDialog';
import { entryEditTarget, type EntryEditTarget } from '../../clipboard/controller/entryEdit';

import { BatchToolbar, VirtualPicker } from "@deziro/ui-react/patterns";
import "@deziro/ui-react/styles/core.css";
import "@deziro/ui-react/styles/preset-menu.css";
import "../../../styles/main-tag-manager.css";

const QrCodeDialog = lazy(() => import('../../clipboard/components/QrCodeDialog'));

interface TagManagerProps {
    t: (key: string) => string;
    theme: string;
    recipe?: ResolvedTheme;
    language?: Locale;
    compactMode?: boolean;
    isWindowPinned?: boolean;
    privacyProtection?: boolean;
    tagColors?: Record<string, string>;
    richTextSnapshotPreview?: boolean;
    onCompactModeChange?: (compact: boolean) => void;
}
function captureTagAuthority(reveal: boolean) {
    const access = beginPrivacyAccess(reveal ? 'reveal' : 'list');
    const expectedHostInstanceId = getMainSettingsInstance();
    if (!access || !expectedHostInstanceId) return null;
    return {
        expectedHostInstanceId,
        expectedPrivacyEpoch: access.epoch,
        isCurrent: () => access.isCurrent() && getMainSettingsInstance() === expectedHostInstanceId,
    };
}

function reviewNoticeText(message: TagReviewNotice, t: (key: string) => string): string {
    switch (message.kind) {
        case 'changed': return t('tag_selection_changed');
        case 'limit': return t('tag_selection_limit').replace('{limit}', String(MAX_TAG_BATCH_IDS));
        case 'manual-copy': return t('wayland_manual_copy_done');
        case 'deleted': return t('tag_batch_deleted').replace('{count}', String(message.count));
        case 'failed': return errorMessage(message.error) || t('tag_action_failed');
    }
}

export default function TagManager({ t, theme, recipe, language = 'zh', compactMode = false, isWindowPinned = false,
    privacyProtection = true, tagColors, richTextSnapshotPreview = false, onCompactModeChange }: TagManagerProps) {
    const library = useTagLibrary();
    const capabilities = usePlatformCapabilities();
    const privacy = usePrivacySession();
    const privacyActive = privacy.phase === 'ready' && privacy.snapshot?.session.active === true;
    const { selectedTag, selectTag, refresh } = library;
    const [tagSearch, setTagSearch] = useState('');
    const [tagSearchComposing, setTagSearchComposing] = useState(false);
    const debouncedTagSearch = useDebounce(tagSearch, 300, !tagSearchComposing);
    const { split } = useSettingsLayout();
    const [collapsed, setCollapsed] = useState(false);
    const [pickerOpen, setPickerOpen] = useState(false);
    const [tagReview] = useState(createTagReview);
    const { managementMode, selection, selectionVersion, selectedCount, allSelected, canReview, revealAccess, notice } =
        useSyncExternalStore(tagReview.subscribe, tagReview.getSnapshot);
    const revealAll = revealAccess?.isCurrent() === true;
    const dialogScope = JSON.stringify([selectedTag, library.query, library.sortBy]);
    const confirmationScope = String(selectionVersion);
    const ready = privacy.phase === 'ready';
    const [menuOpen, setMenuOpen] = useState(false);
    const [selectedId, setSelectedId] = useState<number | null>(null);
    const [tagDialogs] = useState(() => createTagDialogs(desktopHistory, captureTagAuthority));
    const { dialog, value, busy, issue, confirmPersistence } = useSyncExternalStore(tagDialogs.subscribe, tagDialogs.getSnapshot);
    const dialogDescription = useId();
    const dialogError = issue ? (errorMessage(issue.detail) || t(issue.key)) : null;
    const [entryToEdit, setEntryToEdit] = useState<EntryEditTarget | null>(null);
    const closeEntryEditor = useCallback(() => setEntryToEdit(null), []);
    const [qrEntry, setQrEntry] = useState<QrTarget | null>(null);
    const closeQr = useCallback(() => setQrEntry(null), []);
    const [actionError, setActionError] = useState(false);
    const root = useRef<HTMLDivElement>(null);
    const menuButton = useRef<HTMLButtonElement>(null);
    const manageButton = useRef<HTMLButtonElement>(null);
    const pickerButton = useRef<HTMLButtonElement>(null);
    const pickerId = useId();
    const menuTriggerId = useId();
    const menuId = menuTriggerId + "-menu";
    const tagListId = useId();
    const searchInput = useRef<HTMLInputElement>(null);
    const tagNameInput = useRef<HTMLInputElement>(null);
    const tagTextInput = useRef<HTMLTextAreaElement>(null);
    const tagSearchInput = useRef<HTMLInputElement>(null);
    const tagList = useRef<VirtuosoHandle>(null);
    const list = useRef<VirtuosoHandle>(null);
    const focusSequence = useRef(0);
    const mounted = useRef(true);
    const colors = tagColors ?? library.colors;
    const filteredTags = useMemo(() => {
        return library.tags.filter(tag => matchesTagName(tag.name, debouncedTagSearch));
    }, [library.tags, debouncedTagSearch]);
    const notifyError = useCallback(() => { if (mounted.current) setActionError(true); }, []);
    const clearRevealError = useCallback(() => { if (mounted.current) setActionError(false); }, []);
    const onManualCopy = useCallback(() => {
        setActionError(false);
        tagReview.showNotice({ kind: 'manual-copy' });
    }, [tagReview]);
    const changed = refresh;
    useEffect(() => subscribePrivacyInvalidation(scope => {
        setQrEntry(entry => scope === 'all' || entry?.protected ? null : entry);
        tagReview.invalidate(scope);
        tagDialogs.invalidate(scope);
        if (scope === 'all') setMenuOpen(false);
    }), [tagDialogs, tagReview]);

    useEffect(() => {
        mounted.current = true;
        return () => {
            mounted.current = false;
            focusSequence.current += 1;
            tagReview.invalidate('all');
            tagDialogs.invalidate('all');
        };
    }, [tagDialogs, tagReview]);
    useEffect(() => { setEntryToEdit(null); setActionError(false); setSelectedId(null); setMenuOpen(false); }, [selectedTag, library.query, library.sortBy]);
    useLayoutEffect(() => {
        tagReview.setContext({
            tag: selectedTag, query: library.query, sort: library.sortBy, revision: library.contentRevision,
            privacyGeneration: privacy.generation, ready, loading: library.loading, error: library.error,
            total: library.total, deletions: library.deletions,
        });
    }, [tagReview, selectedTag, library.query, library.sortBy, library.contentRevision,
        privacy.generation, ready, library.loading, library.error, library.total, library.deletions]);
    useLayoutEffect(() => {
        tagDialogs.followScope({ view: dialogScope, batch: confirmationScope });
    }, [tagDialogs, dialogScope, confirmationScope, busy]);
    useEffect(() => {
        if (!actionError) return;
        const timer = setTimeout(() => setActionError(false), 4000);
        return () => clearTimeout(timer);
    }, [actionError]);
    useEffect(() => { setPickerOpen(false); }, [split]);
    useEffect(() => {
        if (!split && !pickerOpen) setTagSearchComposing(false);
    }, [split, pickerOpen]);

    const toggleManagement = () => {
        tagReview.toggleManagement();
        setMenuOpen(false);
        setPickerOpen(false);
    };

    const openDialog = useCallback((next: TagDialogIntent) => {
        if (!tagDialogs.open(next, dialogScope, tagSearch)) { notifyError(); return; }
        setMenuOpen(false);
        setPickerOpen(false);
    }, [tagDialogs, dialogScope, tagSearch, notifyError]);

    const openBatchDelete = () => {
        const confirmation = tagReview.prepareDelete(library.items[0]?.host_instance_id, beginPrivacyAccess());
        if (confirmation) openDialog(confirmation);
        else notifyError();
    };
    const editItem = useCallback((item: ClipboardEntry, revealedDetail?: ClipboardEntry) => {
        const revealed = revealedDetail?.id === item.id && revealedDetail.host_instance_id === item.host_instance_id;
        const target = entryEditTarget(item, revealed, beginPrivacyAccess);
        if (!target) { notifyError(); return; }
        setEntryToEdit(target);
    }, [notifyError]);
    const deleteItem = useCallback((item: ClipboardEntry) => openDialog({
        kind: 'deleteItem', id: item.id, hostInstanceId: item.host_instance_id, sensitive: isSensitiveEntry(item),
    }), [openDialog]);
    const closeDialog = () => {
        if (busy) return;
        if (dialog?.kind === 'createTag' && !split) requestAnimationFrame(() => pickerButton.current?.focus());
        tagDialogs.close();
    };

    const focusVirtualItem = (selector: string, scroll: () => void) => {
        const request = ++focusSequence.current;
        const focus = (target: HTMLElement) => { target.scrollIntoView({ block: 'nearest' }); target.focus({ preventScroll: true }); };
        const existing = root.current?.querySelector<HTMLElement>(selector);
        if (existing) { focus(existing); return; }
        const attempt = (remaining: number) => requestAnimationFrame(() => {
            if (!mounted.current || request !== focusSequence.current) return;
            const target = root.current?.querySelector<HTMLElement>(selector);
            if (target) focus(target);
            else if (remaining > 0) { scroll(); attempt(remaining - 1); }
        });
        scroll(); attempt(30);
    };

    const saveDialog = async () => {
        const outcome = await tagDialogs.submit({
            view: dialogScope, batch: confirmationScope,
            tags: library.tags, items: library.items, privacyActive, protectSensitive: privacyProtection,
        });
        if (!outcome) return;
        if (outcome.kind === 'retired-write' || (outcome.kind === 'saved' && !mounted.current)) {
            // Refresh the live view without projecting deletions from a retired Host or selection.
            void emit('clipboard-changed', undefined).catch(console.error);
            return;
        }
        if (!mounted.current) return;
        if (outcome.kind === 'selection-changed') {
            tagReview.clearSelection({ kind: 'changed' });
        } else if (outcome.kind === 'batch-failed') {
            tagReview.clearSelection({ kind: 'failed', error: outcome.error });
            changed();
        } else if (outcome.kind === 'saved') {
            if (outcome.selectTag !== undefined) selectTag(outcome.selectTag);
            if (outcome.createdTag) {
                setTagSearch('');
                if (!split) requestAnimationFrame(() => pickerButton.current?.focus());
            }
            if (outcome.removedIds) library.removeItems(new Set(outcome.removedIds), outcome.deletedCount);
            else changed();
            if (outcome.deletedCount !== undefined) {
                tagReview.clearSelection({ kind: 'deleted', count: outcome.deletedCount });
            }
            void emit('clipboard-changed', outcome.removedIds ? { removedIds: outcome.removedIds } : undefined).catch(console.error);
        }
    };

    const handleKeyboard = (event: KeyboardEvent<HTMLDivElement>) => {
        if (event.nativeEvent.isComposing || event.nativeEvent.keyCode === 229) return;
        const target = event.target as HTMLElement;
        if (target.closest('dialog')) return;
        if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 'f') {
            event.preventDefault(); searchInput.current?.focus(); return;
        }
        const editable = target.closest('textarea, input:not([type="checkbox"])');
        if (managementMode && !editable) {
            if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 'a') { event.preventDefault(); tagReview.selectAll(); return; }
            if (event.key === 'Escape') { event.preventDefault(); toggleManagement(); manageButton.current?.focus(); return; }
            if (event.key === 'Delete' && selectedTag && selectedCount > 0 && !busy) {
                event.preventDefault(); openBatchDelete(); return;
            }
        }
        if (target.closest('input, textarea, [role="menu"]')) return;
        if (event.key === 'F2' && !managementMode && selectedTag && !protectedTag(selectedTag)) {
            event.preventDefault(); openDialog({ kind: 'renameTag', tag: selectedTag }); return;
        }
        const tagIndex = target.dataset.tagIndex;
        if (tagIndex !== undefined && ['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(event.key)) {
            const index = Number(tagIndex);
            const next = Math.max(0, Math.min(filteredTags.length - 1, event.key === 'Home' ? 0 : event.key === 'End' ? filteredTags.length - 1 : index + (event.key === 'ArrowDown' ? 1 : -1)));
            event.preventDefault();
            focusVirtualItem(`[data-tag-index="${next}"]`, () => tagList.current?.scrollToIndex({ index: next, align: 'start' }));
        }
        const itemIndex = target.dataset.entryIndex;
        if (itemIndex !== undefined && ['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(event.key)) {
            const next = Math.max(0, Math.min(library.items.length - 1, event.key === 'Home' ? 0 : event.key === 'End' ? library.items.length - 1 : Number(itemIndex) + (event.key === 'ArrowDown' ? 1 : -1)));
            event.preventDefault();
            focusVirtualItem(`[data-entry-index="${next}"]`, () => list.current?.scrollToIndex({ index: next, align: 'center' }));
        }
    };

    const isTextDialog = dialog?.kind === 'createItem';
    const deletingEntries = dialog?.kind === 'deleteItem' || dialog?.kind === 'deleteSelection';
    const deleteMessage = dialog?.kind === 'deleteItem' ? t('confirm_delete_desc')
        : dialog?.kind === 'deleteSelection' ? t(dialog.selection.mode === 'all' ? 'tag_batch_delete_all_confirm' : 'tag_batch_delete_confirm')
            .replace('{count}', String(dialog.count)).replace('{tag}', dialog.tag)
            : null;
    const protectedDialog = dialog?.kind === 'createItem' && protectedTag(dialog.tag);
    const isNameDialog = dialog?.kind === 'createTag' || dialog?.kind === 'renameTag';
    const destructiveTag = dialog?.kind === 'removeTag' && protectedTag(dialog.tag);
    const dialogTitle = dialog?.kind === 'deleteSelection' ? t('tag_batch_delete_title') : dialog?.kind === 'createTag' ? t('tag_create') : dialog?.kind === 'renameTag' ? t('tag_rename')
        : dialog?.kind === 'removeTag' ? destructiveTag ? t('tag_sensitive_delete_title') : t('tag_remove_title').replace('{tag}', dialog.tag)
            : dialog?.kind === 'createItem' ? t('add_item') : t('confirm_delete');
    const menuOptions: MenuOption[] = selectedTag ? [
        { id: "sort", label: t(library.sortBy === "time" ? "sort_usage" : "sort_time"), icon: <ArrowDownWideNarrow size={14} /> },
        { id: "rename", label: t("tag_rename"), icon: <Edit2 size={14} />, disabled: protectedTag(selectedTag) },
        { id: "remove", label: t(protectedTag(selectedTag) ? "common_delete" : "tag_remove"), icon: <Trash2 size={14} />,
            disabled: protectedTag(selectedTag) && privacyProtection, separatorBefore: true },
    ] : [];
    const pickMenuAction = (id: string) => {
        if (!selectedTag) return;
        switch (id) {
            case "sort": library.setSortBy(library.sortBy === "time" ? "count" : "time"); return;
            case "rename": openDialog({ kind: "renameTag", tag: selectedTag }); return;
            case "remove": openDialog({ kind: "removeTag", tag: selectedTag });
        }
    };
    const pickerItems = useMemo(() => filteredTags.map(tag => ({ ...tag, id: tag.name, label: `${tag.name} · ${tag.count}` })), [filteredTags]);
    const scoped = recipe !== undefined;
    const Control = scoped ? Button : "button";
    const searchAppearance = scoped ? "scoped" : "desktop";
    const iconClass = (active = false) => scoped ? "tag-manager-icon" : `btn-icon${active ? ' active' : ''}`;
    const renderTagRail = () => <Virtuoso ref={tagList} id={tagListId} data={filteredTags} fixedItemHeight={38}
        aria-label={t('tags')} computeItemKey={(_, tag) => tag.name}
        itemContent={(index, tag) => <div className="tag-manager-tag-cell"><Control type="button" data-tag-index={index}
            className={scoped ? "tag-manager-tag" : `settings-rail-item tag-manager-tag${selectedTag === tag.name ? ' is-active' : ''}`}
            onClick={() => selectTag(tag.name)} aria-label={`${tag.name} · ${tag.count}`}
            aria-current={selectedTag === tag.name ? 'page' : undefined} title={`${tag.name} · ${tag.count}`}>
            {collapsed ? <span className="tag-manager-tag-initial" aria-hidden="true">{Array.from(tag.name)[0]}</span>
                : <><span className="tag-manager-tag-name">{tag.name}</span><small>{tag.count}</small></>}
        </Control></div>} />;

    const panel = <div ref={root} className={`tag-manager${split && collapsed ? ' tag-manager--collapsed' : ''}`} onKeyDown={handleKeyboard}>
        {split && <aside className={scoped ? "tag-manager-rail" : "settings-rail tag-manager-rail"} aria-label={t('tags')}>
            <div className="tag-manager-rail-tools">
                <Control type="button" className={iconClass()} onClick={() => setCollapsed(current => !current)}
                    title={t(collapsed ? 'tag_expand_navigation' : 'tag_collapse_navigation')} aria-label={t(collapsed ? 'tag_expand_navigation' : 'tag_collapse_navigation')}>
                    {collapsed ? <ChevronRight size={16} /> : <ChevronLeft size={16} />}
                </Control>
                {!collapsed && <Control type="button" className={iconClass()} title={t('tag_create')} aria-label={t('tag_create')} onClick={() => openDialog({ kind: 'createTag' })}><Plus size={16} /></Control>}
            </div>
            {collapsed ? <Control type="button" className={`${iconClass()} tag-manager-rail-search-toggle`} title={t('tag_search_label')} aria-label={t('tag_search_label')}
                onClick={() => {
                    requestMainEditorFocus();
                    setCollapsed(false);
                    requestAnimationFrame(() => tagSearchInput.current?.focus());
                }}><Search size={15} /></Control>
                : <SearchInput appearance={searchAppearance} containerClassName="tag-manager-rail-search" iconSize={13} ref={tagSearchInput}
                    value={tagSearch} onChange={event => setTagSearch(event.target.value)}
                    onCompositionStart={() => setTagSearchComposing(true)}
                    onCompositionEnd={event => { setTagSearch(event.currentTarget.value); setTagSearchComposing(false); }}
                    onBlur={() => setTagSearchComposing(false)} placeholder={t('tag_search_label')} aria-label={t('tag_search_label')} />}
            <div className="tag-manager-tag-list" aria-busy={library.metadataLoading}>
                {renderTagRail()}
            </div>
            {collapsed && <Control type="button" className={`${iconClass()} tag-manager-rail-add`} title={t('tag_create')} aria-label={t('tag_create')} onClick={() => openDialog({ kind: 'createTag' })}><Plus size={16} /></Control>}
        </aside>}
        <section className="tag-manager-content" aria-label={selectedTag ?? t('tag_manager')}>
            <div className="tag-manager-toolbar">
                {split ? <span className="tag-manager-current" title={selectedTag ?? t('tags')}>
                    <Tag size={14} aria-hidden="true" /><span>{selectedTag ?? t('tags')}</span>
                </span>
                    : <Control ref={pickerButton} type="button" aria-haspopup="dialog"
                        className={["tag-manager-current tag-manager-picker-trigger", !scoped && "btn-icon",
                            !scoped && pickerOpen && "active"].filter(Boolean).join(" ")}
                        aria-label={`${t('tags')}: ${selectedTag ?? t('tags')}`} title={selectedTag ?? t('tags')}
                        aria-expanded={pickerOpen} aria-controls={pickerOpen ? pickerId : undefined}
                        onClick={() => {
                            if (!pickerOpen) requestMainEditorFocus();
                            setMenuOpen(false);
                            setPickerOpen(!pickerOpen);
                        }}
                        onKeyDown={event => {
                            if (event.nativeEvent.isComposing || event.nativeEvent.keyCode === 229) return;
                            if (['ArrowDown', 'ArrowUp'].includes(event.key)) { event.preventDefault(); setMenuOpen(false); setPickerOpen(true); }
                        }}>
                        <Tag size={14} aria-hidden="true" /><span>{selectedTag ?? t("tags")}</span>
                        <ChevronDown size={13} aria-hidden="true" />
                    </Control>}
                {!split && pickerOpen && <VirtualPicker id={pickerId} label={t('tag_search_label')} listLabel={t('tags')}
                    trigger={pickerButton} query={tagSearch} items={pickerItems} selected={selectedTag}
                    rowHeight={38} visibleRows={6} busy={library.metadataLoading || tagSearch !== debouncedTagSearch}
                    classNames={{ panel: scoped ? "deziro-virtual-picker tag-manager-picker" : "item-context-menu tag-manager-picker",
                        tools: "tag-manager-picker-tools", list: "tag-manager-tag-list", cell: "tag-manager-tag-cell",
                        option: scoped ? "deziro-virtual-picker-option tag-manager-tag" : "item-context-menu__item tag-manager-tag",
                        highlighted: scoped ? undefined : "item-context-menu__item--active",
                        empty: scoped ? undefined : "dc-tag-filter-empty" }}
                    renderInput={input => <SearchInput {...input} appearance={searchAppearance} containerClassName="tag-manager-picker-search" iconSize={13} />}
                    renderOption={tag => <><span className={scoped ? "tag-manager-tag-name" : "tag-manager-tag-name item-context-menu__item-label"}>{tag.name}</span><small>{tag.count}</small></>}
                    empty={<span role="status">{t(library.metadataLoading ? 'common_loading' : library.metadataError ? 'tag_load_failed' : 'tag_no_matching_tags')}</span>}
                    action={<Control type="button" className={iconClass()} title={t('tag_create')} aria-label={t('tag_create')}
                        onClick={() => openDialog({ kind: 'createTag' })}><Plus size={16} /></Control>}
                    onQueryChange={setTagSearch} onCompositionChange={setTagSearchComposing}
                    onDismiss={() => { setPickerOpen(false); setTagSearchComposing(false); }}
                    onChoose={tag => selectTag(tag.id)} />}
                <Control type="button" className={iconClass(compactMode)} onClick={() => onCompactModeChange?.(!compactMode)}
                    disabled={!onCompactModeChange} title={t(compactMode ? 'tag_mode_detailed' : 'tag_mode_simple')}
                    aria-label={t(compactMode ? 'tag_mode_detailed' : 'tag_mode_simple')} aria-pressed={compactMode}>
                    {compactMode ? <List size={16} /> : <ListCollapse size={16} />}
                </Control>
                <Control type="button" className={iconClass(revealAll)}
                    disabled={busy || (!revealAll && !canReview)}
                    aria-pressed={revealAll} title={t(revealAll ? 'tag_hide_all' : 'tag_reveal_all')} aria-label={t(revealAll ? 'tag_hide_all' : 'tag_reveal_all')}
                    onClick={() => {
                        if (!tagReview.toggleReveal(() => captureTagAuthority(true))) { notifyError(); return; }
                        clearRevealError();
                        clearRichTextSnapshots(); void hideCompactPreviewGlobal();
                    }}>
                    {revealAll ? <EyeOff size={16} /> : <Eye size={16} />}
                </Control>
                <Control ref={manageButton} type="button" className={iconClass(managementMode)}
                    disabled={busy || (!managementMode && !selectedTag)} aria-pressed={managementMode} onClick={toggleManagement}
                    title={t(managementMode ? 'tag_manage_done' : 'tag_manage')} aria-label={t(managementMode ? 'tag_manage_done' : 'tag_manage')}>
                    {managementMode ? <Check size={16} /> : <ListChecks size={16} />}
                </Control>
                <Control type="button" className={iconClass()} disabled={!selectedTag || managementMode || busy} title={t('add_item')} aria-label={t('add_item')}
                    onClick={() => { if (selectedTag) openDialog({ kind: 'createItem', tag: selectedTag }); }}><Plus size={16} /></Control>
                <Control id={menuTriggerId} ref={menuButton} type="button" className={iconClass(menuOpen)}
                    title={t('tag_actions')} aria-label={t('tag_actions')} disabled={!selectedTag || managementMode || busy}
                    aria-haspopup="menu" aria-expanded={menuOpen} aria-controls={menuOpen ? menuId : undefined}
                    onClick={() => { setPickerOpen(false); setMenuOpen(current => !current); }}
                    onKeyDown={event => {
                        if (event.nativeEvent.isComposing || event.nativeEvent.keyCode === 229) return;
                        if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
                            event.preventDefault(); setPickerOpen(false); setMenuOpen(true);
                        }
                    }}><MoreHorizontal size={17} /></Control>
                {menuOpen && selectedTag && menuButton.current && <AnchoredMenu id={menuId} label={t('tag_actions')} anchor={menuButton.current}
                    options={menuOptions} align="end" appearance={scoped ? undefined : "desktop"} onDismiss={() => setMenuOpen(false)} onPick={pickMenuAction} />}
            </div>
            <SearchInput appearance={searchAppearance} containerClassName="tag-manager-search" ref={searchInput}
                    value={library.query} maxLength={256} disabled={!selectedTag}
                    onChange={event => library.setQuery(event.target.value)} placeholder={t('tag_content_search')} aria-label={t('tag_content_search')}
                    onCompositionStart={() => library.setIsComposing(true)}
                    onCompositionEnd={event => { library.setQuery(event.currentTarget.value); library.setIsComposing(false); }}
                    onBlur={() => library.setIsComposing(false)}
                    onKeyDown={event => {
                        if (event.nativeEvent.isComposing || event.nativeEvent.keyCode === 229) return;
                        if (event.key === 'Escape' && library.query) { event.stopPropagation(); library.setQuery(''); }
                    }}
                    action={library.query && selectedTag && <Control type="button"
                        className={scoped ? "tag-manager-clear" : "btn-icon tag-manager-clear"}
                        aria-label={t('tag_clear_search')} onClick={() => library.setQuery('')}><X size={13} aria-hidden="true" /></Control>} />
            {managementMode && <BatchToolbar className="tag-manager-batch-toolbar"
                count={t('tag_selected_count').replace('{count}', String(selectedCount))}
                leading={<Control type="button" className={`${iconClass()} tag-manager-text-button`} aria-pressed={allSelected}
                    disabled={busy || !canReview} onClick={tagReview.selectAll}>
                    {t(allSelected ? 'tag_clear_selection' : library.query ? 'tag_select_all_matches' : 'tag_select_all')}
                </Control>}>
                <Control type="button" className={`${iconClass()} tag-manager-text-button tag-manager-batch-delete`}
                    disabled={busy || selectedCount === 0 || !selectedTag} onClick={openBatchDelete}>
                    {t('common_delete')}
                </Control>
            </BatchToolbar>}
            <div className="history-list-container tag-manager-results" aria-busy={library.loading}>
                {library.loading || (library.metadataLoading && library.tags.length === 0) ? <div className="tag-manager-empty" role="status"><LoaderCircle className="tag-manager-spinner" size={22} /></div>
                    : library.items.length ? <div className="virtual-list-wrapper"><Virtuoso ref={list} key={`${selectedTag}:${library.query}:${library.sortBy}`} data={library.items}
                        computeItemKey={(_, item) => item.id} endReached={library.loadMore} increaseViewportBy={100}
                        itemContent={(index, item) => <TagHistoryRow key={`${item.host_instance_id}:${item.id}`} item={item} index={index} selected={selectedId === item.id}
                            compactMode={compactMode} isWindowPinned={isWindowPinned}
                            bulkReveal={revealAccess} onExcludeBulkReveal={tagReview.excludeReveal}
                            managementMode={managementMode} selectedForDeletion={managementMode && isTagEntrySelectable(item.id) && tagEntrySelected(selection, item.id)}
                            onToggleSelection={tagReview.toggleEntry}
                            richTextSnapshotPreview={richTextSnapshotPreview} theme={theme} language={language} t={t} tagColors={colors} capabilities={capabilities}
                            onSelect={setSelectedId} onEdit={editItem} onDelete={deleteItem} onQRCode={setQrEntry} onChanged={changed} onManualCopy={onManualCopy} onError={notifyError} onRevealAction={clearRevealError} />}
                        components={{ Footer: () => library.loadingMore ? <div className="tag-manager-loading"><LoaderCircle size={15} className="tag-manager-spinner" /></div> : null }} /></div>
                        : <div className="tag-manager-empty">{t(library.error || library.metadataError ? 'tag_load_failed' : !selectedTag ? (library.tags.length ? 'tag_select_hint' : 'tag_library_empty') : library.query ? 'tag_no_matching_entries' : 'tag_no_entries')}</div>}
            </div>
            {(notice || actionError) && <div className="tag-manager-notice" role={notice && notice.kind !== 'failed' && notice.kind !== 'limit' ? 'status' : 'alert'}>
                {notice ? reviewNoticeText(notice, t) : t('tag_action_failed')}
                <Control type="button" className={iconClass()} aria-label={t('common_close')} onClick={() => { setActionError(false); tagReview.showNotice(null); }}><X size={13} /></Control></div>}
        </section>
        {dialog && <EditorDialog scoped={scoped} title={dialogTitle} closeLabel={t('common_close')} busy={busy} onClose={closeDialog}
            wide={isTextDialog} initialFocus={isNameDialog ? tagNameInput : isTextDialog ? tagTextInput : undefined}
            descriptionId={deleteMessage ? dialogDescription : undefined}>
            <form onSubmit={event => { event.preventDefault(); if (!busy) void saveDialog(); }}>
                {isNameDialog && (scoped
                    ? <Field label={t('tag_name')} ref={tagNameInput} value={value} maxLength={80} readOnly={busy}
                        onChange={event => tagDialogs.setValue(event.target.value)} />
                    : <label className="tag-manager-field"><span>{t('tag_name')}</span><input ref={tagNameInput} className="search-input"
                        value={value} maxLength={80} readOnly={busy} onChange={event => tagDialogs.setValue(event.target.value)} /></label>)}
                {isTextDialog && <label className="tag-manager-field" data-privacy-protected={protectedDialog ? 'true' : undefined}
                    onDragStart={event => { if (protectedDialog) event.preventDefault(); }}>
                    <span>{t('input_content_placeholder')}</span>
                    <textarea ref={tagTextInput} className={scoped ? undefined : "modal-textarea"} value={value}
                        readOnly={busy} onChange={event => tagDialogs.setValue(event.target.value)} spellCheck={false} />
                </label>}
                {isTextDialog && privacyActive && <>
                    <label className="privacy-manual-confirm"><input type="checkbox" checked={confirmPersistence} disabled={busy}
                        onChange={event => tagDialogs.confirmPersistence(event.target.checked)} /><span>{t('privacy_manual_confirm')}</span></label>
                    <p className="privacy-manual-hint">{t('privacy_manual_hint')}</p>
                </>}
                {dialog.kind === 'removeTag' && <p className="confirm-dialog-message">{t(destructiveTag ? 'tag_sensitive_delete_hint' : 'tag_remove_hint')}</p>}
                {deleteMessage && <p className="confirm-dialog-message" id={dialogDescription}>{deleteMessage}</p>}
                {dialogError && <p className="tag-manager-dialog-error" role="alert">{dialogError}</p>}
                <DialogActions cancelLabel={t('cancel')} onCancel={closeDialog} busy={busy} submit
                    classes={scoped ? scopedEditorActionClasses : confirmationActionClasses}
                    confirmDisabled={((isNameDialog || isTextDialog) && !value.trim())
                        || (isTextDialog && (privacy.phase !== 'ready' || (privacyActive && !confirmPersistence)))}
                    confirmLabel={t(deletingEntries || destructiveTag ? 'common_delete'
                        : dialog.kind === 'removeTag' ? 'tag_remove' : dialog.kind === 'createTag' ? 'tag_create' : 'common_save')} />
            </form>
        </EditorDialog>}
        {entryToEdit && <EntryEditDialog scoped={scoped} target={entryToEdit} t={t} onClose={closeEntryEditor} />}
        {qrEntry && <Suspense fallback={null}>
            <QrCodeDialog target={qrEntry} language={language} theme={scoped ? theme : undefined} onClose={closeQr} />
        </Suspense>}
    </div>;

    // Keep the manager and its draft state mounted if deferred CSS arrives mid-edit.
    if (!recipe) return <OverlayHost>{panel}</OverlayHost>;
    return <ThemeRoot className={isBuiltinTheme(theme) ? "tag-manager-theme desktop-toolbar-theme" : "tag-manager-theme"}
        theme={recipe} overrides={{ fontSize: undefined }}>{panel}</ThemeRoot>;
}

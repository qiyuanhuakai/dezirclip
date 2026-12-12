import { desktopHistory } from '../../../shared/desktop/history';
import { useEffect, useImperativeHandle, useMemo, useRef, useState, type KeyboardEvent, type Ref, type RefObject } from 'react';
import { Virtuoso, type VirtuosoHandle } from 'react-virtuoso';
import { Tag } from 'lucide-react';
import { getTagColor } from '../../../shared/lib/utils';
import { usePrivacySession } from '../../../shared/hooks/usePrivacySession';
import { beginPrivacyAccess, privacyListGeneration, subscribePrivacyInvalidation } from '../../../shared/lib/privacySession';
import { matchesTagName } from '../../../shared/lib/tagQuery';
import { useDebounce } from '../../../shared/hooks/useDebounce';

export interface TagFilterPickerHandle {
    handleInputKeyDown: (event: KeyboardEvent<HTMLInputElement>) => void;
}

interface TagFilterPickerProps {
    ref?: Ref<TagFilterPickerHandle>;
    id: string;
    tags: string[];
    colors: Record<string, string>;
    query: string;
    isComposing: boolean;
    theme: string;
    inputRef: RefObject<HTMLInputElement | null>;
    t: (key: string) => string;
    onSelect: (tag: string) => void;
    onClose: () => void;
}

export default function TagFilterPicker({ ref, id, tags, colors, query, isComposing, theme, inputRef, t, onSelect, onClose }: TagFilterPickerProps) {
    const privacy = usePrivacySession();
    const list = useRef<VirtuosoHandle>(null);
    const [activeTag, setActiveTag] = useState<string | null>(null);
    const [catalog, setCatalog] = useState<string[] | null>(null);
    const [catalogError, setCatalogError] = useState(false);
    const [revision, setRevision] = useState(0);
    const debouncedQuery = useDebounce(query, 300, !isComposing);
    const listGeneration = privacyListGeneration();
    useEffect(() => subscribePrivacyInvalidation(scope => { if (scope === 'all') { setCatalog(null); setActiveTag(null); } }), []);
    useEffect(() => {
        let disposed = false;
        if (privacy.phase !== 'ready') return;
        void desktopHistory.tagCounts(beginPrivacyAccess("list")).then(info => {
            if (!disposed) { setCatalog(Object.keys(info).sort((a, b) => a.localeCompare(b))); setCatalogError(false); }
        }).catch(() => { if (!disposed) setCatalogError(true); });
        return () => { disposed = true; };
    }, [revision, privacy.phase, listGeneration]);
    const candidates = catalog ?? tags;
    const filtered = useMemo(() => {
        return privacy.phase === 'ready' ? candidates.filter(tag => matchesTagName(tag, debouncedQuery)) : [];
    }, [candidates, debouncedQuery, privacy.phase]);
    // A late catalog may insert rows before the highlighted history tag.
    // Keep the exact tag selected, never the replacement at its old index.
    const active = activeTag === null ? -1 : filtered.indexOf(activeTag);
    useEffect(() => { setActiveTag(null); }, [query]);
    useEffect(() => {
        if (activeTag !== null && active < 0) setActiveTag(null);
    }, [activeTag, active]);
    useEffect(() => {
        if (active < 0) {
            list.current?.scrollToIndex(0);
            return;
        }
        const target = document.getElementById(`${id}-${active}`);
        if (target) target.scrollIntoView({ block: 'nearest' });
        else list.current?.scrollToIndex({ index: active, align: 'start' });
    }, [active, filtered, id]);
    useEffect(() => {
        const input = inputRef.current;
        if (active >= 0) input?.setAttribute('aria-activedescendant', `${id}-${active}`);
        else input?.removeAttribute('aria-activedescendant');
        return () => input?.removeAttribute('aria-activedescendant');
    }, [active, id, inputRef]);

    useImperativeHandle(ref, () => ({
        handleInputKeyDown(event) {
            if (event.nativeEvent.isComposing || event.ctrlKey || event.metaKey || event.altKey) return;
            if (event.key === 'Escape') {
                event.preventDefault(); event.stopPropagation(); onClose(); return;
            }
            if (event.key === 'Enter' && active >= 0 && filtered[active]) {
                event.preventDefault(); event.stopPropagation(); onSelect(filtered[active]); return;
            }
            if (!filtered.length) return;
            if (['ArrowDown', 'ArrowUp'].includes(event.key) || (active >= 0 && ['Home', 'End'].includes(event.key))) {
                event.preventDefault(); event.stopPropagation();
                const next = event.key === 'Home' ? 0 : event.key === 'End' ? filtered.length - 1
                    : active < 0 ? event.key === 'ArrowDown' ? 0 : filtered.length - 1
                        : Math.max(0, Math.min(filtered.length - 1, active + (event.key === 'ArrowDown' ? 1 : -1)));
                setActiveTag(filtered[next]);
            }
        },
    }), [active, filtered, onClose, onSelect]);

    const label = t('tags');
    return <div className="dc-tag-filter-picker" onBlur={event => {
        if (event.relatedTarget !== inputRef.current && !event.currentTarget.contains(event.relatedTarget)) onClose();
    }} onKeyDown={event => {
        if (event.key === 'Escape') { event.preventDefault(); event.stopPropagation(); inputRef.current?.focus(); onClose(); }
    }}>
        <div className="dc-tag-filter-heading">
            <span><Tag size={13} aria-hidden="true" />{label}</span>
            <small>{filtered.length}</small>
        </div>
        {catalogError && <button type="button" className="dc-tag-filter-retry" onMouseDown={event => event.preventDefault()}
            onClick={() => { setRevision(value => value + 1); inputRef.current?.focus(); }}>
            {t('tag_load_failed')} · {t('common_retry')}
        </button>}
        {filtered.length ? <div className={`dc-tag-filter-size-${Math.min(filtered.length, 6)}`}>
            <Virtuoso ref={list} id={id} role="listbox" tabIndex={-1} aria-label={label} className="dc-tag-virtual-list" data={filtered} fixedItemHeight={36}
                computeItemKey={(_, tag) => tag} itemContent={(index, tag) => <div className="dc-tag-filter-row">
                    <button id={`${id}-${index}`} type="button" role="option" aria-selected={active === index} tabIndex={-1}
                        className={active === index ? "dc-tag-filter-option dc-tag-filter-active" : "dc-tag-filter-option"} data-tag={tag}
                        onMouseDown={event => event.preventDefault()} onClick={() => onSelect(tag)}>
                        <span className="dc-tag-dot" style={{ backgroundColor: colors[tag] || getTagColor(tag, theme) }} />
                        <span>{tag}</span>
                    </button>
                </div>} />
        </div> : <div id={id} className="dc-tag-filter-empty" role="listbox" aria-label={label}>
            {t(catalog === null && !catalogError ? 'common_loading' : 'tag_no_matching_tags')}
        </div>}
    </div>;
}

import { useCallback, useEffect, useImperativeHandle, useMemo, useRef, useState, type RefObject, useSyncExternalStore } from "react";
import { SearchInput, Tabs, TabsView, type TabOption } from "@deziro/ui-react/controls";
import { CharacterGrid } from "@deziro/ui-react/patterns";
import { isBuiltinTheme } from "@deziro/ui-react/theme-ids";
import { ThemeRoot } from "@deziro/ui-react/theme";
import { Plus, X } from "lucide-react";
import { captureFavoriteAccess, desktopResources } from "../../../shared/desktop/resources";
import { copyHistorySelection } from "../../../shared/lib/copyHistorySelection";
import { subscribePrivacyInvalidation } from "../../../shared/lib/privacySession";
import { createCharacterSend } from "../controller/characterSend";
import { createFavoritePicker } from "../controller/favoritePicker";
import { createFavoriteDrop } from "../controller/favoriteDrop";
import { readFavoriteDrop, readFavoriteDropUrl } from "../browserFavoriteDrop";
import { getCurrentWindow } from "../../../shared/lib/desktopWindow";
import { nativeFileDragActive } from "../../../shared/lib/nativeFileDrag";
import { invoke } from "../../../shared/lib/desktopInvoke";
import { usePrivacySession } from "../../../shared/hooks/usePrivacySession";
import { usePlatformCapabilities } from "../../../shared/hooks/usePlatformCapabilities";
import type { FavoriteFileDrop } from "../../app/hooks/useNativeFileDrop";
import { open } from "../../../shared/desktop/dialog";
import { schedulePreview } from "../../../shared/lib/previewQueue";
import { characterPageSize, loadCharacterSearch } from "../characterCatalog";
import { createEmojiFavorites, favoriteImageExtensions } from "../emojiFavorites";
import { emojiPreview, hasSymbolPreview, symbolPreview } from "../characterPreview";
import { emojiTabs, type EmojiTab } from "../types";
import { builtinThemeRecipe, portableThemeRecipe } from "../../../shared/lib/builtinThemeRecipe";
import { getAppliedColorMode, subscribeAppliedColorMode } from "../../../shared/lib/themeRuntime";
import "@deziro/ui-react/styles/core.css";
import "../../../styles/emoji.css";

interface EmojiPanelProps {
  t: (key: string) => string;
  theme: string;
  surfaceOpacity: number;
  favorites: string[];
  setFavorites: (val: string[] | ((prev: string[]) => string[])) => void;
  activeTab: EmojiTab;
  setActiveTab: (val: EmojiTab) => void;
  nativeFileDrop: RefObject<FavoriteFileDrop | null>;
  saveSetting: (key: string, val: string) => void;
}

function FavoriteImage({ path, name, generation }: { path: string; name: string; generation: number }) {
  const image = useRef<HTMLImageElement>(null);
  const [visible, setVisible] = useState(false);
  const [result, setResult] = useState<{ path: string; src: string; generation: number } | null>(null);
  useEffect(() => {
    const target = image.current;
    if (!target) return;
    const observer = new IntersectionObserver(([entry]) => setVisible(entry.isIntersecting), { rootMargin: "80px" });
    observer.observe(target);
    return () => observer.disconnect();
  }, []);
  useEffect(() => {
    const controller = new AbortController();
    setResult(null);
    const access = visible ? captureFavoriteAccess() : null;
    if (!access) return;
    void schedulePreview(controller.signal, async () => desktopResources.favoritePreview(path, access)).then(src => {
      if (!controller.signal.aborted && access.isCurrent() && /^data:image\/(png|jpeg|gif|webp);base64,[A-Za-z0-9+/=]+$/.test(src)) {
        setResult({ path, src, generation });
      }
    }).catch(() => undefined);
    return () => controller.abort();
  }, [path, visible, generation]);
  const src = visible && result?.path === path && result.generation === generation ? result.src : undefined;
  return <img ref={image} decoding="async" src={src} alt={name} />;
}

const EmojiPanel = ({ t, theme, surfaceOpacity, favorites, setFavorites, activeTab, setActiveTab, nativeFileDrop, saveSetting }: EmojiPanelProps) => {
  const mode = useSyncExternalStore(subscribeAppliedColorMode, getAppliedColorMode);
  const recipe = theme === "scifi" ? builtinThemeRecipe(theme, mode) : portableThemeRecipe(theme, mode);
  const [query, setQuery] = useState("");
  const [limit, setLimit] = useState(characterPageSize);
  const [searchCharacters, setSearchCharacters] = useState<Awaited<ReturnType<typeof loadCharacterSearch>> | false | null>(null);
  const wantsCatalog = activeTab !== "favorites";
  useEffect(() => {
    if (!wantsCatalog) return;
    let cancelled = false;
    loadCharacterSearch().then(search => {
      if (!cancelled) setSearchCharacters(() => search);
    }).catch(() => {
      if (!cancelled) setSearchCharacters(false);
    });
    return () => { cancelled = true; };
  }, [wantsCatalog]);
  const loadMore = useCallback(() => setLimit(amount => amount + characterPageSize), []);
  const matches = useMemo(() => {
    if (activeTab === "favorites" || !searchCharacters) return [];
    const groups = searchCharacters(activeTab, query);
    if (activeTab !== "symbols" || query.trim()) return groups;
    return groups.map(group => ({ ...group, entries: group.entries.filter(entry => hasSymbolPreview(entry.value)) }));
  }, [activeTab, query, searchCharacters]);
  const count = matches.reduce((total, group) => total + group.entries.length, 0);
  let remaining = limit;
  const visibleGroups = matches.flatMap(group => {
    if (remaining <= 0 || !group.entries.length) return [];
    const characters = group.entries.slice(0, remaining);
    remaining -= characters.length;
    return [{ name: t(`emoji_group_${group.id.toLowerCase()}`), characters }];
  });
  const [isDragging, setIsDragging] = useState(false);
  const [deleteTarget, setDeleteTarget] = useState<string | null>(null);
  const [favoritePicker] = useState(createFavoritePicker);
  const selectingImages = useSyncExternalStore(favoritePicker.subscribe, favoritePicker.getSnapshot);
  const [favoriteImportFailed, setFavoriteImportFailed] = useState(false);
  const hasFavorites = favorites.length > 0;

  const privacy = usePrivacySession();
  const favoritesView = useRef({ order: favorites, setFavorites, saveSetting });
  useEffect(() => {
    favoritesView.current = { order: favorites, setFavorites, saveSetting };
  }, [favorites, setFavorites, saveSetting]);
  const [favoriteController] = useState(() => createEmojiFavorites({
    list: desktopResources.favorites,
    importPath: desktopResources.importFavorite,
    importData: desktopResources.importFavoriteData,
    remove: desktopResources.removeFavorite,
  }, {
    order: () => favoritesView.current.order,
    publish: paths => {
      const view = favoritesView.current;
      view.order = paths;
      view.setFavorites(paths);
      view.saveSetting("app.emoji_favorites", JSON.stringify(paths));
    },
    reportFailure: setFavoriteImportFailed,
  }));
  const [favoriteDrop] = useState(() => createFavoriteDrop({
    import: favoriteController.import,
    readUrl: readFavoriteDropUrl,
    fileFailed: error => console.warn("Failed to read dropped file:", error),
  }));
  const captureFavoriteAction = () => {
    const access = captureFavoriteAccess();
    return access ? favoriteController.bind(access) : null;
  };

  useEffect(() => {
    const retire = () => {
      favoritePicker.retire();
      favoriteDrop.retire();
    };
    const unsubscribe = subscribePrivacyInvalidation(scope => { if (scope === "all") retire(); });
    return () => {
      unsubscribe();
      retire();
      favoriteController.invalidate();
    };
  }, [favoriteController, favoriteDrop, favoritePicker]);
  useEffect(() => {
    if (activeTab !== "favorites" || privacy.phase !== "ready") return;
    const access = captureFavoriteAccess();
    if (access) void favoriteController.reconcile(access);
    return () => favoriteController.cancelRead();
  }, [activeTab, favoriteController, privacy.generation, privacy.phase]);

  useImperativeHandle(nativeFileDrop, () => ({
    finishHover: () => setIsDragging(false),
    importPaths: (paths, access) => favoriteController.importPaths(paths, favoriteController.bind(access)),
  }));

  const { report, foregroundClipboard } = usePlatformCapabilities();
  const [characterSend] = useState(createCharacterSend);
  const sendNotice = useSyncExternalStore(characterSend.subscribe, characterSend.getSnapshot);
  useEffect(() => {
    const unsubscribe = subscribePrivacyInvalidation(scope => { if (scope === "all") characterSend.retire(); });
    return () => {
      unsubscribe();
      characterSend.retire();
    };
  }, [characterSend]);
  const handleSend = (content: string, contentType: string) => characterSend.send({ content, contentType }, {
    manualCopy: report?.native_wayland === true,
    foregroundClipboard: foregroundClipboard && import.meta.env.MODE !== "mygo",
  }, {
    capture: captureFavoriteAccess,
    foregroundCopy: (character, access) => invoke<void>("copy_foreground_emoji", {
      ...character, expectedPrivacyEpoch: access.epoch, expectedHostInstanceId: access.hostInstanceId,
    }),
    transfer: (character, access, paste) => copyHistorySelection({
      ...character, paste, id: 0, deleteAfterUse: false, pasteWithFormat: false, pasteImageAsBase64: false,
      expectedPrivacyEpoch: access.epoch, expectedHostInstanceId: access.hostInstanceId,
    }, t, "send_emoji"),
  });

  const handleTabChange = (tab: EmojiTab) => {
    setLimit(characterPageSize);
    setActiveTab(tab);
    saveSetting("app.emoji_panel_tab", tab);
  };

  const handleSelectFiles = () => {
    const access = captureFavoriteAction();
    if (!access) return;
    void favoritePicker.choose({
      isCurrent: () => access.isCurrent(),
      pick: () => open({
        title: t("emoji_add_files"),
        multiple: true,
        filters: [{ name: t("native_images"), extensions: [...favoriteImageExtensions] }]
      }),
      importPaths: paths => favoriteController.importPaths(paths, access),
      reportFailure: setFavoriteImportFailed,
    });
  };

  const handleDomDropDataTransfer = (transfer: DataTransfer | null) => {
    if (!transfer) return;
    const access = captureFavoriteAction();
    if (access) return favoriteDrop.drop(readFavoriteDrop(transfer), access);
  };

  useEffect(() => {
    const appWindow = getCurrentWindow();

    const unlistenEnter = appWindow.listen("tauri://drag-enter", () => {
      if (!nativeFileDragActive()) setIsDragging(true);
    });
    const unlistenLeave = appWindow.listen("tauri://drag-leave", () => {
      setIsDragging(false);
    });

    return () => {
      void unlistenEnter.then(unlisten => unlisten());
      void unlistenLeave.then(unlisten => unlisten());
    };
  }, []);

  useEffect(() => {
    const handleDragOver = (event: globalThis.DragEvent) => {
      event.preventDefault();
      if (event.dataTransfer) {
        event.dataTransfer.dropEffect = nativeFileDragActive() ? "none" : "copy";
      }
      if (!nativeFileDragActive() && !isDragging) setIsDragging(true);
    };

    const handleDragLeave = (event: globalThis.DragEvent) => {
      if (event.relatedTarget === null) {
        setIsDragging(false);
      }
    };

    const handleDrop = (event: globalThis.DragEvent) => {
      event.preventDefault();
      setIsDragging(false);
      if (!nativeFileDragActive()) void handleDomDropDataTransfer(event.dataTransfer);
    };

    window.addEventListener("dragover", handleDragOver);
    window.addEventListener("dragleave", handleDragLeave);
    window.addEventListener("drop", handleDrop);

    return () => {
      window.removeEventListener("dragover", handleDragOver);
      window.removeEventListener("dragleave", handleDragLeave);
      window.removeEventListener("drop", handleDrop);
    };
  }, [isDragging]);

  const searchLabel = t("emoji_search");
  const updateQuery = (value: string) => {
    setQuery(value);
    setLimit(characterPageSize);
  };
  const emptyFavoritesTitle = hasFavorites ? undefined : t("emoji_empty");
  const favoritesHint = t(hasFavorites ? "emoji_fav_tip" : "emoji_fav_hint");
  const favoritesStatus = selectingImages ? t("common_loading") : favoriteImportFailed ? t("native_favorites_failed") : undefined;
  const addFavoriteLabel = t("emoji_add_files") || "添加表情";
  const dropFavoriteLabel = t("emoji_fav_drop");
  const activePanel = (
    <>
      {sendNotice !== "idle" && <div role="status">{t(sendNotice)}</div>}
      {activeTab !== "favorites" && <>
        <SearchInput appearance={recipe ? "scoped" : "desktop"} containerClassName="emoji-search"
          type="text" role="searchbox" aria-label={searchLabel} placeholder={searchLabel} value={query}
          onChange={event => updateQuery(event.currentTarget.value)}
          onCompositionEnd={recipe || isBuiltinTheme(theme) ? event => updateQuery(event.currentTarget.value) : undefined} />
        <CharacterGrid appearance="desktop" groups={visibleGroups}
          empty={searchCharacters === null ? t("common_loading") : searchCharacters ? t("emoji_search_empty") : t("emoji_catalog_load_failed")}
          key={`${activeTab}:${query}`}
          onSelect={value => handleSend(value, "text")}
          getPreview={activeTab === "symbols" ? symbolPreview : emojiPreview}
          onLoadMore={count > limit ? loadMore : undefined} />
      </>}

      {activeTab === "favorites" && (
        <div className="emoji-fav-region"
          onClick={() => setDeleteTarget(null)}
          onContextMenu={(e) => {
            if ((e.target as HTMLElement).closest(".emoji-fav-card")) return;
            setDeleteTarget(null);
          }}
          onDragOver={(e) => {
            e.preventDefault();
            if (!isDragging) setIsDragging(true);
          }}
          onDragLeave={(e) => {
            if (e.currentTarget.contains(e.relatedTarget as Node)) return;
            setIsDragging(false);
          }}
          onDrop={(e) => {
            e.preventDefault();
            e.stopPropagation();
            setIsDragging(false);
            void handleDomDropDataTransfer(e.dataTransfer);
          }}
        >
          <div className="emoji-content">
            <div className="emoji-fav-grid">
              <div className="emoji-fav-card emoji-fav-add">
                <button type="button" className="emoji-fav-preview emoji-fav-add-btn" title={addFavoriteLabel}
                  disabled={selectingImages} onClick={event => { event.stopPropagation(); void handleSelectFiles(); }}>
                  <Plus size={18} /><span>{addFavoriteLabel}</span>
                </button>
              </div>
              {favorites.map(path => {
                const name = path.split(/[/\\]/).pop() || path;
                return <div key={path} className="emoji-fav-card" data-delete-visible={deleteTarget === path} onContextMenu={event => {
                  event.preventDefault();
                  event.stopPropagation();
                  setDeleteTarget(path);
                }}>
                  <button type="button" className="btn-icon emoji-fav-remove" title={t("delete") || "删除"} onClick={event => {
                    event.stopPropagation();
                    const access = captureFavoriteAccess();
                    if (access) void favoriteController.remove(path, access);
                  }}><X size={12} /></button>
                  <button type="button" className="emoji-fav-preview" title={name} onClick={() => handleSend(path, "image")}>
                    <FavoriteImage path={path} name={name} generation={privacy.generation} />
                  </button>
                </div>;
              })}
            </div>
            {!isDragging && (emptyFavoritesTitle && !favoritesStatus ? <div className="emoji-fav-empty">
              <div className="emoji-empty-title">{emptyFavoritesTitle}</div>
              <div className="emoji-empty-desc">{favoritesHint}</div>
            </div> : <div className="emoji-fav-tip" role={favoritesStatus ? "status" : undefined}>{favoritesStatus || favoritesHint}</div>)}
          </div>
          {isDragging && dropFavoriteLabel && <div className="emoji-fav-drop-hint" role="status">{dropFavoriteLabel}</div>}
        </div>
      )}
    </>
  );
  const labels = { emoji: t("emoji_tab"), symbols: t("emoji_symbols_tab"), favorites: t("emoji_favorites") };
  const tabs: TabOption<EmojiTab>[] = emojiTabs.map(id => ({
    id, label: labels[id], panel: id === activeTab ? activePanel : null,
  }));
  const tabProps = { label: t("emoji_panel"), value: activeTab, onChange: handleTabChange, tabs, focusPanel: false };
  const panel = recipe ? <Tabs {...tabProps} /> : (
    <TabsView {...tabProps} listClassName="emoji-tabs" panelClassName="emoji-tab-panel"
      renderTab={({ key, ...button }, selected) =>
        <button key={key} {...button} aria-label={typeof button.children === "string" ? button.children : undefined}
          className={"btn-icon emoji-tab" + (selected ? " active" : "")} />} />
  );
  return recipe ? (
    <ThemeRoot theme={recipe} surfaceOpacity={surfaceOpacity}
      className="emoji-panel emoji-panel--themed" overrides={{ fontSize: undefined }}>
      {panel}
    </ThemeRoot>
  ) : <div className="emoji-panel">{panel}</div>;
};

export default EmojiPanel;

import { useCallback, useEffect, useImperativeHandle, useMemo, useRef, useState, type RefObject, useSyncExternalStore } from "react";
import { CharacterPanel, CharacterSearch, CharacterTabs, EmojiGrid, type EmojiTab } from "@deziro/ui-react/components/EmojiPicker";
import { captureFavoriteAccess, desktopResources, type FavoriteResourceAccess } from "../../../shared/desktop/resources";
import { copyHistorySelection } from "../../../shared/lib/copyHistorySelection";
import { subscribePrivacyInvalidation } from "../../../shared/lib/privacySession";
import { createCharacterSend } from "../controller/characterSend";
import { createFavoritePicker } from "../controller/favoritePicker";
import { getCurrentWindow } from "../../../shared/lib/desktopWindow";
import { nativeFileDragActive } from "../../../shared/lib/nativeFileDrag";
import { invoke } from "../../../shared/lib/desktopInvoke";
import { usePrivacySession } from "../../../shared/hooks/usePrivacySession";
import { usePlatformCapabilities } from "../../../shared/hooks/usePlatformCapabilities";
import type { FavoriteFileDrop } from "../../app/hooks/useNativeFileDrop";
import { open } from "../../../shared/desktop/dialog";
import { EmojiAddTile, EmojiFavoritesPanel, EmojiFavoriteTile } from "@deziro/ui-react/components/EmojiFavoriteTiles";
import { schedulePreview } from "../../../shared/lib/previewQueue";
import { characterPageSize, loadCharacterSearch } from "../characterCatalog";
import { createEmojiFavorites, favoriteImageExtensions, favoritePaths, type FavoriteInput } from "../emojiFavorites";
import { emojiPreview, hasSymbolPreview, symbolPreview } from "../characterPreview";

interface EmojiPanelProps {
  t: (key: string) => string;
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

const IMAGE_EXTS = new Set<string>(favoriteImageExtensions);

const isImageFile = (file: File) => {
  if (file.type && file.type.startsWith("image/")) return true;
  const ext = file.name.split(".").pop()?.toLowerCase() || "";
  return IMAGE_EXTS.has(ext);
};

const blobToDataUrl = (blob: Blob) =>
  new Promise<string>((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => {
      if (typeof reader.result === "string") resolve(reader.result);
      else reject(new Error("Invalid file result"));
    };
    reader.onerror = () => reject(reader.error || new Error("File read failed"));
    reader.readAsDataURL(blob);
  });

const fileToDataUrl = (file: File) => blobToDataUrl(file);

const parseSrcset = (srcset: string) => {
  const first = srcset.split(",")[0]?.trim() || "";
  if (!first) return "";
  return first.split(/\s+/)[0] || "";
};

const collectImageUrlsFromHtml = (html: string) => {
  try {
    const doc = new DOMParser().parseFromString(html, "text/html");
    const urls: string[] = [];
    doc.querySelectorAll("img").forEach((img) => {
      const src = img.getAttribute("src") || "";
      const srcset = img.getAttribute("srcset") || "";
      if (src) urls.push(src);
      const srcsetUrl = parseSrcset(srcset);
      if (srcsetUrl) urls.push(srcsetUrl);
    });
    doc.querySelectorAll("source").forEach((source) => {
      const src = source.getAttribute("src") || "";
      const srcset = source.getAttribute("srcset") || "";
      if (src) urls.push(src);
      const srcsetUrl = parseSrcset(srcset);
      if (srcsetUrl) urls.push(srcsetUrl);
    });
    doc.querySelectorAll("a[href]").forEach((anchor) => {
      const href = anchor.getAttribute("href") || "";
      if (href) urls.push(href);
    });
    return urls;
  } catch {
    return [];
  }
};

const getDropUrls = (dt: DataTransfer | null) => {
  if (!dt) return [];
  const urls: string[] = [];
  const uriList = dt.getData("text/uri-list");
  if (uriList) {
    uriList
      .split(/\r?\n/)
      .map((line) => line.trim())
      .filter((line) => line && !line.startsWith("#"))
      .forEach((line) => urls.push(line));
  }
  const html = dt.getData("text/html");
  if (html) {
    urls.push(...collectImageUrlsFromHtml(html));
  }
  const plain = dt.getData("text/plain");
  if (plain) {
    urls.push(plain.trim());
  }
  return Array.from(
    new Set(
      urls
        .map((u) => u.trim())
        .filter((u) => u.length > 0)
    )
  );
};

const EmojiPanel = ({ t, favorites, setFavorites, activeTab, setActiveTab, nativeFileDrop, saveSetting }: EmojiPanelProps) => {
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
    const emojis = group.entries.slice(0, remaining);
    remaining -= emojis.length;
    return [{ name: t(`emoji_group_${group.id.toLowerCase()}`), emojis }];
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
  const captureFavoriteAction = () => {
    const access = captureFavoriteAccess();
    return access ? favoriteController.bind(access) : null;
  };

  useEffect(() => {
    const unsubscribe = subscribePrivacyInvalidation(scope => { if (scope === "all") favoritePicker.retire(); });
    return () => {
      unsubscribe();
      favoritePicker.retire();
      favoriteController.invalidate();
    };
  }, [favoriteController, favoritePicker]);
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

  const addFavoriteFiles = async (files: File[], access: FavoriteResourceAccess) => {
    const sources: FavoriteInput[] = [];
    for (const file of files) {
      if (!access.isCurrent()) return;
      if (!isImageFile(file)) continue;
      const path = (file as { path?: string }).path;
      if (path) {
        if (favoritePaths([path]).length) sources.push({ path });
      } else {
        try {
          sources.push({ dataUrl: await fileToDataUrl(file), fileName: file.name });
        } catch (error) {
          console.warn("Failed to read dropped file:", error);
        }
      }
    }
    if (sources.length) await favoriteController.import(sources, access);
  };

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
        filters: [{ name: t("native_images"), extensions: ["png", "jpg", "jpeg", "webp", "gif"] }]
      }),
      importPaths: paths => favoriteController.importPaths(paths, access),
      reportFailure: setFavoriteImportFailed,
    });
  };

  const getFilesFromDataTransfer = (dt: DataTransfer | null): File[] => {
    if (!dt) return [];
    if (dt.files && dt.files.length > 0) {
      return Array.from(dt.files);
    }
    const files: File[] = [];
    if (dt.items) {
      for (let i = 0; i < dt.items.length; i++) {
        const item = dt.items[i];
        if (item.kind === "file") {
          const file = item.getAsFile();
          if (file) files.push(file);
        }
      }
    }
    return files;
  };

  const urlToDataUrl = async (url: string): Promise<string | null> => {
    try {
      const response = await fetch(url);
      if (!response.ok) return null;
      const blob = await response.blob();
      return blobToDataUrl(blob);
    } catch {
      return null;
    }
  };

  const handleDomDropDataTransfer = async (dt: DataTransfer | null) => {
    const access = captureFavoriteAction();
    if (!access) return;
    const files = getFilesFromDataTransfer(dt);
    if (files.length > 0) {
      await addFavoriteFiles(files, access);
      return;
    }
    const urls = getDropUrls(dt);
    const sources: FavoriteInput[] = urls.filter(url => url.startsWith("data:")).map(dataUrl => ({ dataUrl }));
    const httpUrls = urls.filter(url => url.startsWith("http://") || url.startsWith("https://"));
    if (httpUrls.length > 0) {
      const fetched = await Promise.all(httpUrls.map(urlToDataUrl));
      for (const dataUrl of fetched) {
        if (dataUrl) sources.push({ dataUrl });
      }
    }
    if (sources.length) await favoriteController.import(sources, access);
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

  const activePanel = (
    <>
      {sendNotice !== "idle" && <div role="status">{t(sendNotice)}</div>}
      {activeTab !== "favorites" && <>
        <CharacterSearch value={query} label={t("emoji_search")}
          onChange={value => { setQuery(value); setLimit(characterPageSize); }} />
        <EmojiGrid groups={visibleGroups}
          empty={searchCharacters === null ? t("common_loading") : searchCharacters ? t("emoji_search_empty") : t("emoji_catalog_load_failed")}
          key={`${activeTab}:${query}`}
          onSelect={value => handleSend(value, "text")}
          getPreview={activeTab === "symbols" ? symbolPreview : emojiPreview}
          onLoadMore={count > limit ? loadMore : undefined} />
      </>}

      {activeTab === "favorites" && (
        <EmojiFavoritesPanel
          emptyTitle={hasFavorites ? undefined : t("emoji_empty")}
          hint={t(hasFavorites ? "emoji_fav_tip" : "emoji_fav_hint")}
          status={selectingImages ? t("common_loading") : favoriteImportFailed ? t("native_favorites_failed") : undefined}
          dragging={isDragging}
          dropLabel={t("emoji_fav_drop")}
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
            <EmojiAddTile label={t("emoji_add_files") || "添加表情"} disabled={selectingImages} onAdd={() => void handleSelectFiles()} />
            {favorites.map((path) => {
              const name = path.split(/[/\\]/).pop() || path;
              const isDeleteVisible = deleteTarget === path;
              return (
                <EmojiFavoriteTile
                  key={path}
                  name={name}
                  removeLabel={t("delete") || "删除"}
                  removeVisible={isDeleteVisible}
                  onRevealRemove={() => setDeleteTarget(path)}
                  onRemove={() => {
                    const access = captureFavoriteAccess();
                    if (access) void favoriteController.remove(path, access);
                  }}
                  onChoose={() => handleSend(path, "image")}
                >
                  <FavoriteImage path={path} name={name} generation={privacy.generation} />
                </EmojiFavoriteTile>
              );
            })}
        </EmojiFavoritesPanel>
      )}
    </>
  );
  const labels = { emoji: t("emoji_tab"), symbols: t("emoji_symbols_tab"), favorites: t("emoji_favorites") };
  return (
    <CharacterPanel>
      <CharacterTabs label={t("emoji_panel")} value={activeTab} onChange={handleTabChange}
        tabs={(["emoji", "symbols", "favorites"] as const).map(id => ({
          id, label: labels[id], panel: id === activeTab ? activePanel : null,
        }))} />
    </CharacterPanel>
  );
};

export default EmojiPanel;

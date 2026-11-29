import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { CharacterPanel, CharacterSearch, EmojiGrid, EmojiTabs, type EmojiTab } from "@deziro/ui-react/components/EmojiPicker";
import type { DragEvent } from "react";
import { captureResourceAccess, desktopResources } from "../../../shared/desktop/resources";
import { copyHistorySelection } from "../../../shared/lib/copyHistorySelection";
import { getCurrentWindow } from "../../../shared/lib/desktopWindow";
import { invoke } from "../../../shared/lib/desktopInvoke";
import { usePlatformCapabilities } from "../../../shared/hooks/usePlatformCapabilities";
import { open } from "@tauri-apps/plugin-dialog";
import { EmojiAddTile, EmojiFavoritesPanel, EmojiFavoriteTile } from "@deziro/ui-react/components/EmojiFavoriteTiles";
import { schedulePreview } from "../../../shared/lib/previewQueue";
import { characterPageSize, loadCharacterSearch } from "../characterCatalog";
import { emojiPreview, hasSymbolPreview, symbolPreview } from "../characterPreview";

interface EmojiPanelProps {
  t: (key: string) => string;
  favorites: string[];
  setFavorites: (val: string[] | ((prev: string[]) => string[])) => void;
  activeTab: EmojiTab;
  setActiveTab: (val: EmojiTab) => void;
  saveSetting: (key: string, val: string) => void;
}

function FavoriteImage({ path, name }: { path: string; name: string }) {
  const image = useRef<HTMLImageElement>(null);
  const [visible, setVisible] = useState(false);
  const [result, setResult] = useState<{ path: string; src: string } | null>(null);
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
    if (!visible) return;
    void schedulePreview(controller.signal, async () => desktopResources.favoritePreview(path, captureResourceAccess())).then(src => {
      if (!controller.signal.aborted && /^data:image\/(png|jpeg|gif|webp);base64,[A-Za-z0-9+/=]+$/.test(src)) setResult({ path, src });
    }).catch(() => undefined);
    return () => controller.abort();
  }, [path, visible]);
  return <img ref={image} decoding="async" src={visible && result?.path === path ? result.src : undefined} alt={name} />;
}

const IMAGE_EXTS = new Set(["png", "jpg", "jpeg", "webp", "gif"]);

const normalizePath = (path: string) => path.trim();

const isImagePath = (path: string) => {
  const ext = path.split(".").pop()?.toLowerCase() || "";
  return IMAGE_EXTS.has(ext);
};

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

const resolveDropPaths = (payload: unknown): string[] => {
  if (Array.isArray(payload)) {
    return payload.filter((p): p is string => typeof p === "string");
  }
  if (payload && typeof payload === "object" && "paths" in payload) {
    const maybePaths = (payload as { paths?: unknown }).paths;
    if (Array.isArray(maybePaths)) {
      return maybePaths.filter((p): p is string => typeof p === "string");
    }
  }
  return [];
};

const dedupeFavoritePaths = (paths: string[]) =>
  Array.from(
    new Set(
      paths
        .map(normalizePath)
        .filter((path) => path && isImagePath(path))
    )
  );

const EmojiPanel = ({ t, favorites, setFavorites, activeTab, setActiveTab, saveSetting }: EmojiPanelProps) => {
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
  const [selectingImages, setSelectingImages] = useState(false);
  const [favoriteImportFailed, setFavoriteImportFailed] = useState(false);
  const hasFavorites = favorites.length > 0;

  // The drag-drop listeners below are bound to the window, not to the favorites
  // list: every path that mutates favorites goes through `setFavorites`'s
  // updater form, so none of those handlers ever reads the current array. The
  // only prop they close over is `saveSetting`, and a ref keeps them pointed at
  // the latest one — which is what lets the listener effect run once instead of
  // tearing down and re-registering all seven listeners on every edit.
  const saveSettingRef = useRef(saveSetting);
  useEffect(() => {
    saveSettingRef.current = saveSetting;
  }, [saveSetting]);

  const persistFavorites = (updater: string[] | ((prev: string[]) => string[])) => {
    setFavorites((prev) => {
      const next = dedupeFavoritePaths(typeof updater === "function" ? updater(prev) : updater);
      saveSettingRef.current("app.emoji_favorites", JSON.stringify(next));
      return next;
    });
  };

  const removeFavoritePath = async (path: string) => {
    await desktopResources.removeFavorite(path, captureResourceAccess());
    persistFavorites((prev) => prev.filter((p) => p !== path));
  };

  useEffect(() => {
    if (activeTab !== "favorites") return;

    let cancelled = false;
    Promise.resolve().then(() => desktopResources.favorites(captureResourceAccess()))
      .then((diskPaths) => {
        if (cancelled) return;
        const present = new Set(diskPaths);
        const merged = dedupeFavoritePaths([...favorites.filter(path => present.has(path)), ...diskPaths]);
        const current = dedupeFavoritePaths(favorites);
        if (
          merged.length === current.length &&
          merged.every((path, index) => path === current[index])
        ) {
          return;
        }
        persistFavorites(merged);
      })
      .catch(console.error);

    return () => {
      cancelled = true;
    };
  }, [activeTab, favorites]);

  const addFavoritePaths = async (paths: string[]) => {
    const normalized = dedupeFavoritePaths(paths);
    if (normalized.length === 0) return;
    const saved = await Promise.all(
      normalized.map(async (path) => {
        try {
          return await desktopResources.importFavorite(path, captureResourceAccess());
        } catch (e) {
          console.warn("Failed to save emoji favorite:", e);
          return null;
        }
      })
    );
    const valid = saved.filter((p): p is string => typeof p === "string" && p.length > 0);
    setFavoriteImportFailed(valid.length !== saved.length);
    if (valid.length === 0) return;
    persistFavorites((prev) => Array.from(new Set([...prev, ...valid])));
  };

  const addFavoriteFiles = async (files: FileList | File[]) => {
    const fileList = files instanceof FileList ? Array.from(files) : files;
    const paths: string[] = [];
    const dataUrlFiles: { dataUrl: string; fileName: string }[] = [];

    for (const file of fileList) {
      if (!isImageFile(file)) continue;
      const filePath = (file as { path?: string }).path;
      if (filePath) {
        paths.push(filePath);
      } else {
        try {
          const dataUrl = await fileToDataUrl(file);
          dataUrlFiles.push({ dataUrl, fileName: file.name });
        } catch (e) {
          console.warn("Failed to read dropped file:", e);
        }
      }
    }

    if (paths.length > 0) {
      await addFavoritePaths(paths);
    }

    if (dataUrlFiles.length > 0) {
      const saved = await Promise.all(
        dataUrlFiles.map(async ({ dataUrl, fileName }) => {
          try {
            return await desktopResources.importFavoriteData(dataUrl, captureResourceAccess(), fileName);
          } catch (e) {
            console.warn("Failed to save dropped data url:", e);
            return null;
          }
        })
      );
      const valid = saved.filter((p): p is string => typeof p === "string" && p.length > 0);
      if (valid.length > 0) {
        persistFavorites((prev) => Array.from(new Set([...prev, ...valid])));
      }
    }
  };

  const addFavoriteDataUrls = async (dataUrls: string[]) => {
    const normalized = dataUrls.map((url) => url.trim()).filter((url) => url.startsWith("data:"));
    if (normalized.length === 0) return;
    const saved = await Promise.all(
      normalized.map(async (dataUrl) => {
        try {
          return await desktopResources.importFavoriteData(dataUrl, captureResourceAccess());
        } catch (e) {
          console.warn("Failed to save dropped data url:", e);
          return null;
        }
      })
    );
    const valid = saved.filter((p): p is string => typeof p === "string" && p.length > 0);
    if (valid.length > 0) {
      persistFavorites((prev) => Array.from(new Set([...prev, ...valid])));
    }
  };

  const { report, foregroundClipboard } = usePlatformCapabilities();
  const [sendNotice, setSendNotice] = useState("");
  const handleSend = async (content: string, contentType: string) => {
    setSendNotice("");
    const manualCopy = report?.native_wayland === true;
    try {
      if (foregroundClipboard && import.meta.env.MODE !== "mygo") {
        const access = captureResourceAccess();
        await invoke("copy_foreground_emoji", { content, contentType, expectedPrivacyEpoch: access.epoch });
      } else {
        await copyHistorySelection({
          content,
          contentType,
          paste: !manualCopy,
          id: 0,
          deleteAfterUse: false,
          pasteWithFormat: false,
          pasteImageAsBase64: false
        }, t, "send_emoji");
      }
      if (manualCopy) setSendNotice(t("wayland_manual_copy_done"));
    } catch {
      setSendNotice(t("native_emoji_send_failed"));
    }
  };

  const handleTabChange = (tab: EmojiTab) => {
    setLimit(characterPageSize);
    setActiveTab(tab);
    saveSetting("app.emoji_panel_tab", tab);
  };

  const handleSelectFiles = async () => {
    setSelectingImages(true);
    setFavoriteImportFailed(false);
    try {
      const selected = await open({
        title: t("emoji_add_files"),
        multiple: true,
        filters: [{ name: t("native_images"), extensions: ["png", "jpg", "jpeg", "webp", "gif"] }]
      });
      if (selected) await addFavoritePaths(Array.isArray(selected) ? selected : [selected]);
    } catch {
      setFavoriteImportFailed(true);
    } finally {
      setSelectingImages(false);
    }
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

  const handleDomFiles = async (files: File[] | FileList | null | undefined) => {
    if (!files) return;
    const fileList = files instanceof FileList ? Array.from(files) : files;
    if (fileList.length === 0) return;
    await addFavoriteFiles(fileList);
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
    const files = getFilesFromDataTransfer(dt);
    if (files.length > 0) {
      await handleDomFiles(files);
      return;
    }
    const urls = getDropUrls(dt);
    if (urls.length === 0) return;
    const dataUrls = urls.filter((url) => url.startsWith("data:"));
    if (dataUrls.length > 0) {
      await addFavoriteDataUrls(dataUrls);
    }
    const httpUrls = urls.filter((url) => url.startsWith("http://") || url.startsWith("https://"));
    if (httpUrls.length > 0) {
      const fetchedDataUrls = (await Promise.all(httpUrls.map(urlToDataUrl))).filter(
        (u): u is string => u !== null
      );
      if (fetchedDataUrls.length > 0) {
        await addFavoriteDataUrls(fetchedDataUrls);
      }
    }
  };

  const handleDomDrop = async (event: DragEvent<HTMLDivElement>) => {
    await handleDomDropDataTransfer(event.dataTransfer);
  };

  useEffect(() => {
    const appWindow = getCurrentWindow();

    const unlistenDrop = appWindow.listen("tauri://file-drop", (e) => {
      const paths = resolveDropPaths(e.payload);
      if (paths.length > 0) void addFavoritePaths(paths);
      setIsDragging(false);
    });
    const unlistenHover = appWindow.listen("tauri://file-drop-hover", () => {
      setIsDragging(true);
    });
    const unlistenCancel = appWindow.listen("tauri://file-drop-cancelled", () => {
      setIsDragging(false);
    });
    const unlistenV2Drop = appWindow.listen("tauri://drag-drop", (e) => {
      const paths = resolveDropPaths(e.payload);
      if (paths.length > 0) void addFavoritePaths(paths);
      setIsDragging(false);
    });
    const unlistenV2Enter = appWindow.listen("tauri://drag-enter", () => {
      setIsDragging(true);
    });
    const unlistenV2Leave = appWindow.listen("tauri://drag-leave", () => {
      setIsDragging(false);
    });
    const unlistenNativeEmoji = appWindow.listen("emoji-favorite-drop", (e) => {
      const payload = e.payload as unknown;
      const paths = resolveDropPaths(payload);
      if (paths.length === 0) return;
      const alreadySaved =
        typeof payload === "object" &&
        payload !== null &&
        "alreadySaved" in payload &&
        Boolean((payload as { alreadySaved?: boolean }).alreadySaved);
      if (alreadySaved) {
        persistFavorites((prev) => Array.from(new Set([...prev, ...paths])));
      } else {
        void addFavoritePaths(paths);
      }
      setIsDragging(false);
    });

    return () => {
      unlistenDrop.then((f) => f());
      unlistenHover.then((f) => f());
      unlistenCancel.then((f) => f());
      unlistenV2Drop.then((f) => f());
      unlistenV2Enter.then((f) => f());
      unlistenV2Leave.then((f) => f());
      unlistenNativeEmoji.then((f) => f());
    };
  }, []);

  useEffect(() => {
    const handleDragOver = (event: globalThis.DragEvent) => {
      event.preventDefault();
      if (event.dataTransfer) {
        event.dataTransfer.dropEffect = "copy";
      }
      if (!isDragging) setIsDragging(true);
    };

    const handleDragLeave = (event: globalThis.DragEvent) => {
      if (event.relatedTarget === null) {
        setIsDragging(false);
      }
    };

    const handleDrop = (event: globalThis.DragEvent) => {
      event.preventDefault();
      setIsDragging(false);
      void handleDomDropDataTransfer(event.dataTransfer);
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

  return (
    <CharacterPanel>
      <EmojiTabs active={activeTab} labels={{ emoji: t("emoji_tab"), symbols: t("emoji_symbols_tab"), favorites: t("emoji_favorites") }}
        onChange={handleTabChange} />
      {sendNotice && <div role="status">{sendNotice}</div>}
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
            setIsDragging(false);
            void handleDomDrop(e);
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
                  onRemove={() => { void removeFavoritePath(path).catch(console.error); }}
                  onChoose={() => handleSend(path, "image")}
                >
                  <FavoriteImage path={path} name={name} />
                </EmojiFavoriteTile>
              );
            })}
        </EmojiFavoritesPanel>
      )}
    </CharacterPanel>
  );
};

export default EmojiPanel;

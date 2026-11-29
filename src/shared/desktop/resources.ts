import { invoke as tauriInvoke } from "@tauri-apps/api/core";
import { requirePrivacyViewEpoch } from "../lib/privacyViewState";

type FavoritesResult = { paths: string[]; preview?: string | null };
const isMyGo = import.meta.env.MODE === "mygo";

type ResourceAccess = { epoch?: number };

export function captureResourceAccess(): ResourceAccess {
  try {
    return { epoch: requirePrivacyViewEpoch() };
  } catch (error) {
    if (isMyGo) throw error;
    return {};
  }
}

export const desktopResources = {
  async favoritePreview(path: string, access: ResourceAccess): Promise<string> {
    if (!isMyGo) return tauriInvoke("get_emoji_favorite_resource", { path, expectedEpoch: access.epoch });
    const result = await window.mygo.call<FavoritesResult>("Library.EmojiFavorites", access.epoch, path);
    if (typeof result.preview !== "string") throw new Error("UserResourceUnavailable");
    return result.preview;
  },
  async favorites(access: ResourceAccess): Promise<string[]> {
    if (!isMyGo) return tauriInvoke("list_emoji_favorites", { expectedEpoch: access.epoch });
    return (await window.mygo.call<FavoritesResult>("Library.EmojiFavorites", access.epoch, null)).paths;
  },
  importFavorite(sourcePath: string, access: ResourceAccess): Promise<string> {
    return isMyGo
      ? window.mygo.call("Library.MutateFavorite", access.epoch, "import", sourcePath)
      : tauriInvoke("save_emoji_favorite", { sourcePath, expectedEpoch: access.epoch });
  },
  importFavoriteData(dataUrl: string, access: ResourceAccess, fileName?: string): Promise<string> {
    return isMyGo
      ? window.mygo.call("Library.ImportFavoriteData", access.epoch, dataUrl)
      : tauriInvoke("save_emoji_favorite_data_url", { dataUrl, fileName, expectedEpoch: access.epoch });
  },
  async removeFavorite(path: string, access: ResourceAccess): Promise<void> {
    if (isMyGo) await window.mygo.call("Library.MutateFavorite", access.epoch, "remove", path);
    else await tauriInvoke("remove_emoji_favorite", { path, expectedEpoch: access.epoch });
  },
  async background(expectedPath: string): Promise<string> {
    if (!isMyGo) return tauriInvoke("get_custom_background_resource", { expectedPath });
    const src = await window.mygo.call<string | null>("Library.Background", requirePrivacyViewEpoch(), expectedPath);
    if (!src) throw "CustomBackgroundPending";
    return src;
  },
  backgroundSelected(expectedPath: string): Promise<boolean> {
    return window.mygo.call("Library.BackgroundSelected", requirePrivacyViewEpoch(), expectedPath);
  },
};

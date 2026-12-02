import { invoke as tauriInvoke } from "@tauri-apps/api/core";
import { beginPrivacyAccess, getMainPageStamp } from "../lib/privacySession";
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

export interface FavoriteResourceAccess {
  readonly epoch: number;
  readonly hostInstanceId: string;
  isCurrent(): boolean;
}

export function captureFavoriteAccess(): FavoriteResourceAccess | null {
  const access = beginPrivacyAccess("list");
  const stamp = getMainPageStamp();
  if (!access || !stamp || access.epoch !== stamp.epoch) return null;
  return {
    epoch: access.epoch,
    hostInstanceId: stamp.instanceId,
    isCurrent: () => access.isCurrent() && getMainPageStamp()?.instanceId === stamp.instanceId,
  };
}

function favoriteArgs(access: FavoriteResourceAccess) {
  if (!access.isCurrent()) throw new Error("PrivacyEpochChanged");
  return { expectedEpoch: access.epoch, expectedHostInstanceId: access.hostInstanceId };
}

function favoriteRequest(access: FavoriteResourceAccess, path?: string, mutation?: "import" | "remove") {
  const { expectedEpoch, expectedHostInstanceId } = favoriteArgs(access);
  return window.mygo.call<FavoritesResult>("Library.FavoriteRequest", {
    service_instance_id: expectedHostInstanceId, expected_epoch: expectedEpoch, path, mutation,
  });
}

export const desktopResources = {
  async favoritePreview(path: string, access: FavoriteResourceAccess): Promise<string> {
    if (!isMyGo) return tauriInvoke("get_emoji_favorite_resource", { path, ...favoriteArgs(access) });
    const result = await favoriteRequest(access, path);
    if (typeof result.preview !== "string") throw new Error("UserResourceUnavailable");
    return result.preview;
  },
  async favorites(access: FavoriteResourceAccess): Promise<string[]> {
    if (!isMyGo) return tauriInvoke("list_emoji_favorites", favoriteArgs(access));
    return (await favoriteRequest(access)).paths;
  },
  async importFavorite(sourcePath: string, access: FavoriteResourceAccess): Promise<string> {
    if (!isMyGo) return tauriInvoke("save_emoji_favorite", { sourcePath, ...favoriteArgs(access) });
    const result = await favoriteRequest(access, sourcePath, "import");
    if (result.paths.length !== 1) throw new Error("InvalidFavoriteImportReceipt");
    return result.paths[0];
  },
  importFavoriteData(dataUrl: string, access: FavoriteResourceAccess, fileName?: string): Promise<string> {
    const { expectedEpoch, expectedHostInstanceId } = favoriteArgs(access);
    return isMyGo
      ? window.mygo.call("Library.ImportFavoriteDataOwned", expectedHostInstanceId, expectedEpoch, dataUrl)
      : tauriInvoke("save_emoji_favorite_data_url", { dataUrl, fileName, expectedEpoch, expectedHostInstanceId });
  },
  async removeFavorite(path: string, access: FavoriteResourceAccess): Promise<void> {
    if (isMyGo) await favoriteRequest(access, path, "remove");
    else await tauriInvoke("remove_emoji_favorite", { path, ...favoriteArgs(access) });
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

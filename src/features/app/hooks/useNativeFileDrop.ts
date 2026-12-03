import { useEffect, useLayoutEffect, useRef, type RefObject } from "react";
import { createFileDropController, type FileDropAccess } from "../../clipboard/controller/nativeFileDrop";
import { getCurrentWindow } from "../../../shared/lib/desktopWindow";
import { invoke } from "../../../shared/lib/desktopInvoke";
import { beginPrivacyAccess, getMainPageStamp, getPrivacyViewState } from "../../../shared/lib/privacySession";
import { nativeFileDragActive } from "../../../shared/lib/nativeFileDrag";

export interface FavoriteFileDrop {
  finishHover(): void;
  importPaths(paths: string[], access: FileDropAccess): Promise<void>;
}

type FileDropPage = "history" | "favorites" | "settings" | "tags";

function captureFileDropAccess(): FileDropAccess | null {
  const stamp = getMainPageStamp();
  const access = beginPrivacyAccess("list");
  if (!stamp || !access || access.epoch !== stamp.epoch || getPrivacyViewState().pending) return null;
  return {
    epoch: access.epoch,
    hostInstanceId: stamp.instanceId,
    isCurrent: () => access.isCurrent() && !getPrivacyViewState().pending
      && getMainPageStamp()?.instanceId === stamp.instanceId,
  };
}

export function useNativeFileDrop(
  page: FileDropPage | null,
  favorites: RefObject<FavoriteFileDrop | null>,
  onError: (error: unknown) => void,
  onSaved: () => void,
) {
  const report = useRef({ onError, onSaved });
  const view = useRef<{ page: FileDropPage } | null>(null);
  useLayoutEffect(() => {
    report.current = { onError, onSaved };
  }, [onError, onSaved]);
  useLayoutEffect(() => {
    view.current = page ? { page } : null;
    return () => { view.current = null; };
  }, [page]);

  useEffect(() => {
    let disposed = false;
    const drop = createFileDropController({
      access: captureFileDropAccess,
      copy: (paths, access) => invoke<boolean>("copy_dropped_files", {
        paths, expectedHostInstanceId: access.hostInstanceId, expectedPrivacyEpoch: access.epoch,
      }),
      saved: () => report.current.onSaved(),
      failed: error => report.current.onError(error),
    });
    const stop = getCurrentWindow().listen<{ paths?: unknown }>("tauri://drag-drop", event => {
      const current = view.current;
      const paths = event.payload?.paths;
      if (disposed || !current) return;
      const favoriteTarget = current.page === "favorites" ? favorites.current : null;
      favoriteTarget?.finishHover();
      if (nativeFileDragActive() || !Array.isArray(paths) || !paths.every(path => typeof path === "string")) return;
      const isCurrent = () => !disposed && view.current === current;
      if (current.page === "favorites") {
        if (favoriteTarget) void drop(paths, { kind: "favorites", importPaths: favoriteTarget.importPaths }, isCurrent);
      } else {
        void drop(paths, { kind: "history" }, isCurrent);
      }
    }).catch(error => {
      if (!disposed) report.current.onError(error);
      return () => {};
    });
    const preventNavigation = (event: DragEvent) => {
      if (event.dataTransfer?.types.includes("Files")) {
        event.preventDefault();
        event.dataTransfer.dropEffect = nativeFileDragActive() ? "none" : "copy";
      }
    };
    window.addEventListener("dragover", preventNavigation);
    window.addEventListener("drop", preventNavigation);
    return () => {
      disposed = true;
      void stop.then(unlisten => unlisten());
      window.removeEventListener("dragover", preventNavigation);
      window.removeEventListener("drop", preventNavigation);
    };
  }, [favorites]);
}

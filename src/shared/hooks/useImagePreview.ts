import { useEffect, useState } from "react";
import type { ClipboardEntry } from "../types";
import { usePrivacySession } from "./usePrivacySession";
import { beginPrivacyAccess, invokePrivacyBound, privacyListGeneration, subscribePrivacyInvalidation } from "../lib/privacySession";
import { isRamImageSource, isSensitiveEntry } from "../lib/privacyRuntime";
import { matchesEntryIdentity } from "../lib/historyIdentity";
import { createHistoryThumbnailCache } from "../lib/historyThumbnailCache";
import { schedulePreview } from "../lib/previewQueue";

// The base64 character budget stays within approximately 4 MiB even on
// WebViews that store these strings with two bytes per character.
const thumbnails = createHistoryThumbnailCache(48, 2 * 1024 * 1024);
subscribePrivacyInvalidation(scope => { if (scope === "all") thumbnails.clear(); });

interface PreviewResult {
  entry: ClipboardEntry;
  generation: number;
  src: string | null;
}

export const useImagePreview = (entry: ClipboardEntry, enabled: boolean) => {
  const privacy = usePrivacySession();
  const generation = privacyListGeneration();
  const [result, setResult] = useState<PreviewResult | null>(null);
  const inline = enabled && privacy.phase === "ready" && isRamImageSource(entry.content) ? entry.content : null;
  const epoch = privacy.snapshot?.privacy_epoch;
  const publicEntry = enabled && !isSensitiveEntry(entry);
  const needsRead = publicEntry && !inline && entry.id !== 0 && privacy.phase === "ready" && epoch !== undefined;
  const reusable = needsRead && entry.id > 0 && !!entry.host_instance_id;
  useEffect(() => {
    setResult(null);
    if (!needsRead) return;
    const access = beginPrivacyAccess("list");
    if (!access || access.epoch !== epoch) return;
    const fetchThumbnail = async () => {
      const thumbnail = await invokePrivacyBound<ClipboardEntry>("get_history_resource_preview", {
        id: entry.id, expectedEpoch: access.epoch, maxDimension: 384, expectedHostInstanceId: entry.host_instance_id,
      });
      if (!access.isCurrent() || !matchesEntryIdentity(thumbnail, entry.id, entry.host_instance_id) || isSensitiveEntry(thumbnail)) return null;
      return isRamImageSource(thumbnail.content) ? thumbnail.content : null;
    };
    const controller = new AbortController();
    const read = reusable ? thumbnails.read(entry, fetchThumbnail)
      : { result: schedulePreview(controller.signal, fetchThumbnail), release() {} };
    const finish = (src: string | null) => {
      if (!controller.signal.aborted && access.isCurrent()) setResult({ entry, generation, src });
    };
    void read.result.then(finish, () => finish(null));
    return () => {
      controller.abort();
      read.release();
    };
  }, [entry, needsRead, epoch, generation, reusable]);

  const current = needsRead && result?.entry === entry && result.generation === generation;
  const cached = reusable ? thumbnails.peek(entry) : undefined;
  return {
    src: inline ?? (current ? result.src : cached ?? null),
    pending: needsRead && !current && !cached,
  };
};

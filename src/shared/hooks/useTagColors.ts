import { useEffect, useState } from "react";
import { desktopHistory } from "../desktop/history";
import { listen } from "@tauri-apps/api/event";
import { usePrivacySession } from "./usePrivacySession";

export const useTagColors = () => {
  const [tagColors, setTagColors] = useState<Record<string, string>>({});
  const privacy = usePrivacySession();
  const epoch = privacy.phase === "ready" && !privacy.pending ? privacy.snapshot?.privacy_epoch : undefined;

  useEffect(() => {
    if (epoch === undefined) { setTagColors({}); return; }
    let active = true;
    const fetchTagColors = () => {
      desktopHistory.tagColors()
        .then(colors => { if (active) setTagColors(colors); })
        .catch(console.error);
    };

    fetchTagColors();
    const unlistenColors = listen("tag-colors-updated", fetchTagColors);

    return () => {
      active = false;
      unlistenColors.then((f) => f());
    };
  }, [epoch]);

  return tagColors;
};

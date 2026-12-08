import { usesLegacyThemeDocument } from "../../../shared/lib/themeCatalog";
import type { Locale } from "../../../shared/types";

export const COMPACT_PREVIEW_LABEL = "compact-preview";
export type PreviewRequest = {
    pinned?: boolean;
    requestId: string;
    id: number;
    privacyEpoch: number;
    expectedHostInstanceId?: string;
    allowSensitive: boolean;
    language: Locale;
    theme: string;
    colorMode: "light" | "dark";
    richTextSnapshotPreview: boolean;
    clipboardItemFontSize?: number;
    clipboardTagFontSize?: number;
    maxWidth: number;
    maxHeight: number;
};
export type PreviewLayout = { requestId: string; width: number; height: number };

export type PreviewMount = { imported: boolean; instance: string | null };

export function previewDocument(theme: string, pinned = false) {
    const file = usesLegacyThemeDocument(theme) ? "index.html" : "compact-preview.html";
    return file + "?window=compact-preview" + (pinned ? "&pinned=true" : "");
}

export function previewMount(location: Pick<Location, "pathname" | "search">): PreviewMount {
    return {
        imported: !location.pathname.endsWith("/compact-preview.html"),
        instance: new URLSearchParams(location.search).get("instance"),
    };
}

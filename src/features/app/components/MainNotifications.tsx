import type { CSSProperties } from "react";
import { ProgressToastStack, ToastStack, type ProgressToastItem, type ToastItem } from "@deziro/ui-react/patterns";
import { createDeferredStyles, useDeferredStyles } from "../../../shared/hooks/useDeferredStyles";
import { quoteFamily } from "../../../shared/lib/appearanceRuntime";
import { isBuiltinTheme } from "../../../shared/lib/themePackage";
import { getAppliedColorMode, resolveBuiltinTheme } from "../../../shared/lib/themeRuntime";
import "../../../styles/main-notifications.css";

const notificationStyles = createDeferredStyles(() => import("../../../styles/legacy-notifications.css"), "notifications");

interface NotificationAppearance {
  theme: string;
  mode: "light" | "dark" | undefined;
  surfaceOpacity: number;
  fontMain: string;
  fontMono: string;
}

interface MainNotificationsProps {
  appearance: "desktop" | "scoped";
  toasts: readonly ToastItem[];
  progress: readonly ProgressToastItem[];
  onDismiss: (id: string) => void;
  dismissLabel: string;
}

export function useNotificationAppearance({
  theme, mode, surfaceOpacity, fontMain, fontMono,
}: NotificationAppearance, hasNotices: boolean) {
  // A Tauri notice can arrive before settings are ready. The boot theme
  // already supplies its mode, so only the compatibility paths need old CSS.
  const legacy = import.meta.env.MODE === "mygo" || !isBuiltinTheme(theme);
  const legacyReady = useDeferredStyles(notificationStyles, legacy && hasNotices);
  const scoped = !legacy || !legacyReady;
  const style = scoped ? {
    "--notification-opacity-scale": Number.isFinite(surfaceOpacity)
      ? Math.min(100, Math.max(0, surfaceOpacity)) / 65 : undefined,
    "--notification-font-main": fontMain.trim() ? quoteFamily(fontMain) : undefined,
    "--notification-font-mono": fontMono.trim() ? quoteFamily(fontMono) : undefined,
  } as CSSProperties : undefined;

  const appearance: MainNotificationsProps["appearance"] = scoped ? "scoped" : "desktop";
  return { appearance, container: {
    "data-notification-theme": scoped ? resolveBuiltinTheme(theme) : undefined,
    "data-notification-mode": scoped ? mode ?? getAppliedColorMode() : undefined,
    style,
  } };
}

export default function MainNotifications({ appearance, toasts, progress, onDismiss, dismissLabel }: MainNotificationsProps) {
  return <>
    <ToastStack appearance={appearance} toasts={toasts} />
    <ProgressToastStack appearance={appearance} toasts={progress} onDismiss={onDismiss} dismissLabel={dismissLabel} />
  </>;
}

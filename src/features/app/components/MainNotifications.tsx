import type { CSSProperties } from "react";
import { ProgressToastStack, ToastStack, type ProgressToastItem, type ToastItem } from "@deziro/ui-react/patterns";
import { quoteFamily } from "../../../shared/lib/appearanceRuntime";
import { isBuiltinTheme } from "../../../shared/lib/themePackage";
import "../../../styles/main-notifications.css";

interface MainNotificationsProps {
  theme: string;
  mode: "light" | "dark" | undefined;
  surfaceOpacity: number;
  fontMain: string;
  fontMono: string;
  toasts: readonly ToastItem[];
  progress: readonly ProgressToastItem[];
  onDismiss: (id: string) => void;
  dismissLabel: string;
}

export default function MainNotifications({
  theme, mode, surfaceOpacity, fontMain, fontMono, toasts, progress, onDismiss, dismissLabel,
}: MainNotificationsProps) {
  const scoped = mode !== undefined && isBuiltinTheme(theme);
  const appearance = scoped ? "scoped" : "desktop";
  const style = scoped ? {
    "--notification-opacity-scale": Number.isFinite(surfaceOpacity)
      ? Math.min(100, Math.max(0, surfaceOpacity)) / 65 : undefined,
    "--notification-font-main": fontMain.trim() ? quoteFamily(fontMain) : undefined,
    "--notification-font-mono": fontMono.trim() ? quoteFamily(fontMono) : undefined,
  } as CSSProperties : undefined;

  const stacks = (
    <>
      <ToastStack appearance={appearance} toasts={toasts} />
      <ProgressToastStack appearance={appearance} toasts={progress} onDismiss={onDismiss}
        dismissLabel={dismissLabel} />
    </>
  );
  return scoped
    ? <div className="main-notifications" data-notification-theme={theme} data-mode={mode} style={style}>{stacks}</div>
    : stacks;
}

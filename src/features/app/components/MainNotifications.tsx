import { useMemo, type CSSProperties } from "react";
import { ProgressToastStack, ToastStack, type ProgressToastItem, type ToastItem } from "@deziro/ui-react/patterns";
import type { ResolvedTheme } from "@deziro/ui-react/theme";
import { createDeferredStyles, useDeferredStyles } from "../../../shared/hooks/useDeferredStyles";
import { quoteFamily } from "../../../shared/lib/appearanceRuntime";
import { builtinThemeRecipe } from "../../../shared/lib/builtinThemeRecipe";
import { getCustomTheme } from "../../../shared/lib/themeCatalog";
import { getAppliedColorMode, resolveBuiltinTheme } from "../../../shared/lib/themeRuntime";
import "../../../styles/main-notifications.css";

const notificationStyles = createDeferredStyles(() => import("../../../styles/legacy-notifications.css"), "notifications");

const foregroundColors = {
  "--deziro-notification-ink": ["notificationText", "text"],
  "--deziro-progress-muted": ["notificationMuted", "muted"],
  "--deziro-progress-accent": ["notificationAccent", "accent"],
  "--deziro-progress-error": ["notificationError", "danger"],
} as const;

const surfaceColors = {
  background: ["notificationBackground", "popup", "#ffffff"],
  border: ["notificationBorder", "border", "#000000"],
  track: ["notificationProgressTrack", "surface", "#f3f3f3"],
  "progress-border": ["notificationProgressBorder", "border", "#000000"],
  shadow: ["notificationShadow", undefined, "#000000"],
  highlight: ["notificationHighlight", undefined, "#ffffff"],
} as const;

function notificationPalette(builtin: ResolvedTheme, portable?: ResolvedTheme): Record<string, string> {
  function color(role: string, semantic?: keyof ResolvedTheme["tokens"], fallback = "#000000") {
    return [portable?.colors?.[role], semantic ? portable?.tokens[semantic] : undefined,
      builtin.colors?.[role], semantic ? builtin.tokens[semantic] : undefined]
      .find((value): value is string => typeof value === "string" && /^#[\da-f]{6}([\da-f]{2})?$/i.test(value)) ?? fallback;
  }
  const paint: Record<string, string> = {};
  for (const [property, [role, semantic]] of Object.entries(foregroundColors)) {
    paint[property] = color(role, semantic);
  }
  for (const [name, [role, semantic, fallback]] of Object.entries(surfaceColors)) {
    const hex = color(role, semantic, fallback);
    paint[`--notification-${name}-rgb`] = [1, 3, 5].map(offset => Number.parseInt(hex.slice(offset, offset + 2), 16)).join(", ");
    if (hex.length === 9) paint[`--notification-${name}-alpha`] = String(Number.parseInt(hex.slice(7), 16) / 255);
  }
  return paint;
}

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
  const colorMode = mode ?? getAppliedColorMode();
  const builtin = resolveBuiltinTheme(theme);
  const custom = getCustomTheme(theme);
  const imported = custom?.version === 2 ? custom.recipe.modes[colorMode] : undefined;
  const legacy = import.meta.env.MODE === "mygo" || custom?.version === 1;
  const legacyReady = useDeferredStyles(notificationStyles, legacy && hasNotices);
  const scoped = !legacy || !legacyReady;
  const paint = useMemo(() => notificationPalette(builtinThemeRecipe(builtin, colorMode), imported), [builtin, colorMode, imported]);
  const style = scoped ? {
    ...paint,
    "--notification-opacity-scale": Number.isFinite(surfaceOpacity)
      ? Math.min(100, Math.max(0, surfaceOpacity)) / 65 : undefined,
    "--notification-font-main": fontMain.trim() ? quoteFamily(fontMain) : undefined,
    "--notification-font-mono": fontMono.trim() ? quoteFamily(fontMono) : undefined,
  } as CSSProperties : undefined;

  const appearance: MainNotificationsProps["appearance"] = scoped ? "scoped" : "desktop";
  return { appearance, container: {
    "data-notification-theme": scoped ? builtin : undefined,
    "data-notification-mode": scoped ? colorMode : undefined,
    style,
  } };
}

export default function MainNotifications({ appearance, toasts, progress, onDismiss, dismissLabel }: MainNotificationsProps) {
  return <>
    <ToastStack appearance={appearance} toasts={toasts} />
    <ProgressToastStack appearance={appearance} toasts={progress} onDismiss={onDismiss} dismissLabel={dismissLabel} />
  </>;
}

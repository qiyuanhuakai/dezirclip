import { invoke } from "./desktopInvoke";
import { getCurrentWindow } from "./desktopWindow";
import { mediaSystemIsDark, normalizeColorMode, type ThemeColorMode } from "./themePreference";

// Colour mode resolution shared by the main window and the auxiliary windows.
// The native read is authoritative on Windows (where DWM owns the theme), the
// window read covers Linux, and the media query is the last resort.
//
// The boot path can also read the media preference before IPC is available.
export { mediaSystemIsDark, normalizeColorMode };

export const readNativeSystemIsDark = async (): Promise<boolean | null> => {
  try {
    const mode = await invoke<string>("get_system_theme_mode");
    if (mode === "dark") return true;
    if (mode === "light") return false;
  } catch {
    // Fall through to the Web media detection below.
  }
  return null;
};

export const readWindowSystemIsDark = async (): Promise<boolean | null> => {
  try {
    const mode = await getCurrentWindow().theme();
    return mode === "light" || mode === "dark" ? mode === "dark" : null;
  } catch {
    return null;
  }
};

export const readSystemIsDark = async (): Promise<boolean> =>
  (await readNativeSystemIsDark()) ?? (await readWindowSystemIsDark()) ?? mediaSystemIsDark();

/** True when the app is following the OS theme and must re-resolve on change. */
export const followsSystemTheme = (colorMode: ThemeColorMode): boolean => colorMode === "system";

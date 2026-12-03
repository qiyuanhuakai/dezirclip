import { useEffect, useRef, useState, useSyncExternalStore } from "react";
import { SettingsThemeManager } from "@deziro/ui-react/components/SettingsAppearance";
import { invoke } from "../../../shared/lib/desktopInvoke";
import { ask, open, save } from "../../../shared/desktop/dialog";
import { getCustomTheme, getCustomThemes, replaceCustomThemes, subscribeCustomThemes } from "../../../shared/lib/themeCatalog";
import { MAX_CUSTOM_THEMES, parseThemePackage } from "../../../shared/lib/themePackage";
import { themes as builtinThemes } from "../../../../design/themes.json";
import { captureSettingsAccess } from "../../../shared/desktop/settings";
import { getMainSettingsInstance, subscribePrivacyInvalidation } from "../../../shared/lib/privacySession";
import { createThemeFiles } from "../controller/themeFiles";

type Props = {
  t: (key: string) => string;
  theme: string;
  setTheme: (theme: string) => void;
  saveAppSetting: (key: string, value: string) => void | Promise<boolean | void>;
};
const refreshThemes = async (isCurrent: () => boolean) => {
  const previous = getCustomThemes();
  const result = await invoke<unknown>("get_custom_themes");
  if (isCurrent() && previous === getCustomThemes()) replaceCustomThemes(result);
};

const ThemeManager = ({ t, theme, setTheme, saveAppSetting }: Props) => {
  const themes = useSyncExternalStore(subscribeCustomThemes, getCustomThemes);
  const [controller] = useState(createThemeFiles);
  const view = useSyncExternalStore(controller.subscribe, controller.getSnapshot);
  const currentTheme = useRef(theme);
  currentTheme.current = theme;
  const selected = getCustomTheme(theme);

  useEffect(() => {
    const host = getMainSettingsInstance();
    void controller.refresh({ isCurrent: () => getMainSettingsInstance() === host, refreshCatalog: refreshThemes });
    const unsubscribe = subscribePrivacyInvalidation(scope => { if (scope === "all") controller.retire(); });
    return () => {
      unsubscribe();
      controller.retire();
    };
  }, [controller]);

  const choose = (value: string) => {
    setTheme(value);
    return saveAppSetting("theme", value);
  };
  const change = (action: Parameters<typeof controller.change>[0]) => {
    const host = getMainSettingsInstance();
    const access = captureSettingsAccess();
    if (!host || !access) return;
    const filters = [{ name: "DezirClip Theme", extensions: ["json"] }];
    void controller.change(action, {
      isCurrent: () => access.isCurrent() && getMainSettingsInstance() === host,
      async pickImport() {
        const path = await open({ multiple: false, filters });
        return typeof path === "string" ? path : null;
      },
      pickExport: id => save({ defaultPath: `${id}.json`, filters }),
      confirmRemoval: title => ask(t("theme_delete_confirm"), { title, kind: "warning" }),
      importTheme: async path => parseThemePackage(await invoke<unknown>("import_custom_theme", { path })).id,
      exportTheme: (id, path) => invoke<void>("export_custom_theme", { id, path }),
      removeTheme: id => invoke<void>("delete_custom_theme", { id }),
      refreshCatalog: refreshThemes,
      currentTheme: () => currentTheme.current,
      async chooseTheme(value) {
        if (await choose(value) === false) throw new Error("ThemeSettingNotSaved");
      },
    });
  };
  const full = themes.length >= MAX_CUSTOM_THEMES;
  const error = view.error === null ? "" : [t("theme_operation_failed"), view.error].filter(Boolean).join(" ");
  return <SettingsThemeManager label={t("visual_theme")} builtinLabel={t("theme_builtin")} importedLabel={t("theme_custom")}
    value={theme} disabled={view.busy} importDisabled={full}
    builtins={builtinThemes.map(({ id, labelKey }) => ({ value: id, label: t(labelKey) }))}
    imported={themes.map(item => ({ value: `custom:${item.id}`, label: item.name }))}
    importLabel={t("theme_import")} exportLabel={t("theme_export")} removeLabel={t("theme_delete")}
    limitMessage={full ? t("theme_limit_reached") : undefined} error={error} notice={view.notice ? t(view.notice) : ""} onChange={choose}
    onImport={() => change({ kind: "import" })}
    onExport={() => selected && change({ kind: "export", theme: selected })}
    onRemove={() => selected && change({ kind: "remove", theme: selected })} />;
};

export default ThemeManager;

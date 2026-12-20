import { useContext, useEffect, useRef, useState, useSyncExternalStore } from "react";
import { ChoiceButtons } from "@deziro/ui-react/patterns";
import { Trash2 } from "lucide-react";
import { invoke } from "../../../shared/lib/desktopInvoke";
import { ask, open, save } from "../../../shared/desktop/dialog";
import { getCustomTheme, getCustomThemes, replaceCustomThemes, subscribeCustomThemes } from "../../../shared/lib/themeCatalog";
import { MAX_CUSTOM_THEMES, parseThemePackage } from "../../../shared/lib/themePackage";
import { themes as builtinThemes, nativeThemes } from "../../../../design/themes.json";
import { captureSettingsDialogAccess } from "../../../shared/desktop/settings";
import { getMainSettingsInstance, subscribePrivacyInvalidation } from "../../../shared/lib/privacySession";
import { createThemeFiles } from "../controller/themeFiles";
import { SettingsTheme } from "../hooks/settingsTheme";
import AppearanceActionButton from "./AppearanceActionButton";
import { PortableThemePreview } from "./PortableThemePreview";
import "../styles/theme-manager.css";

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
  const appearance = useContext(SettingsTheme) ? "scoped" : "desktop";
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
    const access = captureSettingsDialogAccess();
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
      inspectTheme: async path => {
        const inspection = await invoke<{ theme: unknown; sha256: string }>("inspect_custom_theme", { path });
        return { ...inspection, theme: parseThemePackage(inspection.theme) };
      },
      importTheme: async (path, expectedSha256) =>
        parseThemePackage(await invoke<unknown>("import_custom_theme", { path, expectedSha256 })).id,
      exportTheme: (id, path) => invoke<void>("export_custom_theme", { id, path }),
      removeTheme: id => invoke<void>("delete_custom_theme", { id }),
      refreshCatalog: refreshThemes,
      currentTheme: () => currentTheme.current,
      async chooseTheme(value) {
        if (await saveAppSetting("theme", value) === false) throw new Error("ThemeSettingNotSaved");
        if (access.isCurrent() && getMainSettingsInstance() === host) setTheme(value);
      },
    });
  };
  const full = themes.length >= MAX_CUSTOM_THEMES;
  const error = view.error === null ? "" : [t("theme_operation_failed"), view.error].filter(Boolean).join(" ");
  const label = t("visual_theme");
  const removeLabel = t("theme_delete");
  return <section className="theme-manager" aria-label={label} aria-busy={view.busy}>
    <div className="theme-manager-heading">
      <span className="item-label">{label}</span>
      <div className="theme-manager-actions">
        <AppearanceActionButton disabled={view.busy || full} onClick={() => change({ kind: "import" })}>
          {t("theme_import")}
        </AppearanceActionButton>
      </div>
    </div>
    <ChoiceButtons appearance={appearance} className="theme-choices appearance-choices" label={t("theme_builtin")} value={theme}
      options={[...builtinThemes, ...nativeThemes].map(({ id, labelKey }) => ({ value: id, label: t(labelKey) }))} disabled={view.busy} onChange={choose} />
    {(selected?.version === 3 || nativeThemes.some(entry => entry.id === theme)) &&
      <p className="theme-manager-hint">{t("theme_native_fallback")}</p>}
    {themes.length > 0 && <ChoiceButtons appearance={appearance} className="theme-custom-list appearance-choices" label={t("theme_custom")}
      value={theme} options={themes.map(item => ({ value: `custom:${item.id}`, label: item.name }))}
      disabled={view.busy} onChange={choose} />}
    {selected && <div className="theme-manager-actions" aria-label={selected.name}>
      <AppearanceActionButton disabled={view.busy} onClick={() => change({ kind: "export", theme: selected })}>
        {t("theme_export")}
      </AppearanceActionButton>
      <AppearanceActionButton aria-label={removeLabel} title={removeLabel} danger
        disabled={view.busy} onClick={() => change({ kind: "remove", theme: selected })}>
        <Trash2 size={14} aria-hidden="true" /><span>{removeLabel}</span>
      </AppearanceActionButton>
    </div>}
    {full && <p className="theme-manager-hint">{t("theme_limit_reached")}</p>}
    {error && <p className="theme-operation-error" role="alert">{error}</p>}
    {view.notice && <p className="theme-manager-hint" role="status">{t(view.notice)}</p>}
    {view.preview && <PortableThemePreview theme={view.preview} t={t} onAnswer={controller.answerPreview} />}
  </section>;
};

export default ThemeManager;

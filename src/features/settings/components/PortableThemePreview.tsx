import { useEffect, useRef } from "react";
import { requestMainEditorFocus } from "../../../shared/lib/focus";
import { Button } from "@deziro/ui-react/controls";
import { DialogView } from "@deziro/ui-react/dialog";
import { ThemeRoot } from "@deziro/ui-react/theme";
import type { PortableThemePackage } from "../../../shared/lib/themePackage";
import { getAppliedColorMode } from "../../../shared/lib/themeRuntime";
import "@deziro/ui-react/styles/core.css";

export function PortableThemePreview({ theme, t, onAnswer }: {
  theme: PortableThemePackage;
  t(key: string): string;
  onAnswer(accepted: boolean): void;
}) {
  useEffect(requestMainEditorFocus, []);
  const cancel = useRef<HTMLButtonElement>(null);
  const modes = theme.recipe.modes;
  return <ThemeRoot theme={modes[getAppliedColorMode()]}>
    <DialogView scoped onDismiss={() => onAnswer(false)} initialFocus={cancel}>
      {titleId => <div className="deziro-dialog-content">
        <h2 id={titleId}>{theme.name}</h2>
        <div style={{ display: "flex", flexWrap: "wrap", gap: "0.5rem", marginBlock: "0.75rem" }}>
          {(["light", "dark"] as const).map(mode => <ThemeRoot key={mode} theme={modes[mode]}>
            <div style={{
              background: "var(--deziro-background)", color: "var(--deziro-text)", border: "1px solid var(--deziro-border)",
              borderRadius: "var(--deziro-radius)", padding: "0.75rem",
            }}>
              {t(mode === "light" ? "theme_preview_light" : "theme_preview_dark")}
              <div aria-hidden="true" style={{
                background: "var(--deziro-accent)", height: "0.25rem", marginTop: "0.5rem", borderRadius: "var(--deziro-radius)",
              }} />
            </div>
          </ThemeRoot>)}
        </div>
        <div className="deziro-dialog-actions">
          <Button type="button" ref={cancel} onClick={() => onAnswer(false)}>{t("common_cancel")}</Button>
          <Button type="button" tone="primary" onClick={() => onAnswer(true)}>{t("theme_import")}</Button>
        </div>
      </div>}
    </DialogView>
  </ThemeRoot>;
}

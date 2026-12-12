import { requestMainEditorFocus } from "../../../shared/lib/focus";
import { Button } from "@deziro/ui-react/controls";
import { DialogView } from "@deziro/ui-react/dialog";
import { ThemeRoot } from "@deziro/ui-react/theme";
import { useContext, useId, useRef, useEffect, useSyncExternalStore } from "react";
import { SettingsTheme } from "../hooks/settingsTheme";
import { selectedThemeRecipe } from "../../../shared/lib/builtinThemeRecipe";
import { getAppliedColorMode, subscribeAppliedColorMode } from "../../../shared/lib/themeRuntime";
import { LegacyModalStyles } from "../../../shared/components/LegacyModalStyles";
import "@deziro/ui-react/styles/core.css";
import "../../../styles/main-settings-update-confirmation.css";

interface UpdateConfirmationProps {
    title: string;
    message: string;
    cancelLabel: string;
    installLabel: string;
    onCancel: () => void;
    onConfirm: () => void;
}

export default function UpdateConfirmation({ title, message, cancelLabel, installLabel, onCancel, onConfirm }: UpdateConfirmationProps) {
    const selection = useContext(SettingsTheme);
    const mode = useSyncExternalStore(subscribeAppliedColorMode, getAppliedColorMode);
    const theme = selection ? selectedThemeRecipe(selection, mode) : undefined;
    const descriptionId = useId();
    useEffect(requestMainEditorFocus, []);
    const cancel = useRef<HTMLButtonElement>(null);
    const Action = theme ? Button : "button";
    const actionClass = theme ? undefined : "btn-icon settings-action";
    const content = (titleId: string) => <>
        <h4 id={titleId}>{title}</h4>
        <p id={descriptionId}>{message}</p>
        <div className={theme ? "update-confirmation-actions" : "setting-btn-group"}>
            <Action type="button" className={actionClass} ref={cancel} onClick={onCancel}>
                {cancelLabel}
            </Action>
            <Action type="button" className={actionClass} tone={theme ? "primary" : undefined} onClick={onConfirm}>
                {installLabel}
            </Action>
        </div>
    </>;
    const dialog = <DialogView scoped={theme !== undefined}
        className={theme ? "update-confirmation" : "settings-update-dialog modal-content confirm-dialog"}
        onDismiss={onCancel} initialFocus={cancel} aria-describedby={descriptionId}>
        {titleId => theme ? <div className="deziro-dialog-content">{content(titleId)}</div> : content(titleId)}
    </DialogView>;
    return theme ? <ThemeRoot theme={theme}>{dialog}</ThemeRoot> : <LegacyModalStyles>{dialog}</LegacyModalStyles>;
}

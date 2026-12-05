import { useEffect, useState, useSyncExternalStore } from "react";
import { SettingsField } from "@deziro/ui-react/components/SettingsField";
import { invoke } from "../../../../shared/lib/desktopInvoke";
import { desktopSettings, captureSettingsAccess } from "../../../../shared/desktop/settings";
import { emit } from "@tauri-apps/api/event";
import SettingsSelect from "../SettingsSelect";
import { getMainSettingsInstance } from "../../../../shared/lib/privacySession";
import { createQuickPasteRenderer } from "../../controller/quickPasteRenderer";

interface RendererProps {
    t: (key: string) => string;
    renderer: string;
}

export default function QuickPasteRendererSetting(props: RendererProps) {
    if (import.meta.env.MODE === "mygo") {
        return <SettingsField detail className="quick-paste-renderer-setting">
            <div className="item-label-group"><span className="item-label">{props.t("quick_paste_renderer")}</span></div>
            <span className="settings-value">MyGo Native</span>
        </SettingsField>;
    }
    return <SelectableRenderer {...props} />;
}

const checkHelper = () => invoke<boolean>("is_quick_paste_surface_helper_installed");

function SelectableRenderer({ t, renderer }: RendererProps) {
    const [controller] = useState(() => createQuickPasteRenderer(renderer));
    const { value, availability, saving, failed } = useSyncExternalStore(controller.subscribe, controller.getSnapshot);
    useEffect(() => {
        void controller.refresh(renderer, checkHelper);
    }, [controller, renderer]);
    useEffect(() => () => controller.retire(), [controller]);

    const changeRenderer = (next: string) => {
        const host = getMainSettingsInstance();
        const access = captureSettingsAccess();
        if (!host || !access) return;
        const isOriginalHost = () => getMainSettingsInstance() === host;
        void controller.change(next, {
            isCurrent: () => access.isCurrent() && isOriginalHost(),
            isOriginalHost,
            checkHelper,
            save: value => desktopSettings.save({ key: "app.quick_paste_renderer", value }, access),
            changed: () => { void emit("settings-changed").catch(console.error); },
        });
    };

    const notice = availability === "checking" ? "quick_paste_renderer_component_checking"
        : availability === "failed" ? "quick_paste_renderer_component_check_failed"
        : availability === "missing" ? value === "mygo"
            ? "quick_paste_renderer_component_missing_preference" : "quick_paste_renderer_component_missing"
        : null;

    return <div className="setting-item setting-item--detail quick-paste-renderer-setting">
        <div className="item-label-group"><label className="item-label" htmlFor="quick-paste-renderer">{t("quick_paste_renderer")}</label></div>
        <SettingsSelect id="quick-paste-renderer" label={t("quick_paste_renderer")} value={value} onChange={changeRenderer} disabled={saving}
            options={[
                { id: "tauri", label: t("quick_paste_renderer_tauri") },
                { id: "mygo", label: t(availability === "missing" || availability === "failed"
                    ? "quick_paste_renderer_mygo_unavailable" : "quick_paste_renderer_mygo"), disabled: availability !== "installed" },
            ]} />
        {notice && <p role="status" className="settings-description">{t(notice)}</p>}
        {failed && <p role="alert" className="quick-paste-renderer-error">{t("quick_paste_renderer_save_failed")}</p>}
    </div>;
}

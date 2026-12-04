import { createToolSettings } from "../../controller/toolSettings";
import { captureSettingsAccess } from "../../../../shared/desktop/settings";
import { SettingsToggle } from "@deziro/ui-react/components/SettingsToggle";
import { SettingsChoices } from "@deziro/ui-react/components/SettingsChoices";
import { SettingsField } from "@deziro/ui-react/components/SettingsField";
import { CaptureEngineStatus, CaptureSettingsActions, CaptureSettingsHeading } from "@deziro/ui-react/components/SettingsCapture";
import NativeFeatureBoundary from "../NativeFeatureBoundary";
import { useCallback, useEffect, useState, type ComponentType, type ReactNode, useSyncExternalStore } from "react";
import { invoke } from "../../../../shared/lib/desktopInvoke";
import { getMainPageStamp, getMainSettingsInstance } from "../../../../shared/lib/privacySession";
import { usePlatformCapabilities, waylandScreenshotHint } from "../../../../shared/hooks/usePlatformCapabilities";
import { quickPasteLayoutSetting } from "../../../../shared/protocol/settings";
import HotkeyRecorder from "../HotkeyRecorder";
import QuickPasteRendererSetting from "./QuickPasteRendererSetting";

interface LabelWithHintProps {
    readonly label: string;
    readonly hint?: string | ReactNode;
    readonly hintKey: string;
}

interface ToolsCaptureSectionProps {
    readonly t: (key: string) => string;
    readonly LabelWithHint: ComponentType<LabelWithHintProps>;
    readonly screenshotEnabled: boolean;
    readonly setScreenshotEnabled: (val: boolean) => void;
    readonly screenshotHotkey: string;
    readonly screenshotFullHotkey: string;
    readonly quickPasteEnabled: boolean;
    readonly setQuickPasteEnabled: (val: boolean) => void;
    readonly quickPasteHotkey: string;
    readonly quickPasteRenderer: string;
    readonly quickPasteLayout: string;
    readonly appSettings: Record<string, string>;
    readonly ocrEnabled: boolean;
    readonly setOcrEnabled: (val: boolean) => void;
    readonly saveAppSetting: (key: string, val: string) => void | Promise<boolean | void>;
}

interface OcrEngineInfo {
    readonly available: boolean;
    readonly engine_name: string;
}

// `check_ocr_engine_available` builds an `OcrService`, and the Linux one runs
// `tesseract --version` and waits for it to exit -- a subprocess per call, with no
// shared cache on the Rust side. Whether an engine is installed cannot change
// while the app runs, but this section is folded away by any resize that drops
// the window back to the narrow layout, which remounted it and probed again.
// Holding the promise at module scope matches the font scan and the CLI lookup
// next door: callers arriving while a probe is in flight share it, later mounts
// reuse the answer, and a rejection clears it so a later visit can retry.
//
// Caching alone is not enough on its own. The backend answers "no engine" as a
// fulfilled `available=false`, not a rejection, so a cached `false` was permanent
// for the life of the webview: installing tesseract mid-session left the badge
// claiming it was missing until the window was rebuilt. `forceRefresh` drops the
// held promise so the row's own retry can ask again, and nothing else calls it --
// no resize and no remount does.
let ocrEngineRequest: Promise<OcrEngineInfo> | null = null;
const loadOcrEngineInfo = (forceRefresh = false): Promise<OcrEngineInfo> => {
    if (forceRefresh) ocrEngineRequest = null;
    ocrEngineRequest ??= invoke<OcrEngineInfo>("check_ocr_engine_available").catch((err: unknown) => {
        ocrEngineRequest = null;
        throw err;
    });
    return ocrEngineRequest;
};

const ToolsCaptureSection = ({
    t,
    LabelWithHint,
    screenshotEnabled,
    setScreenshotEnabled,
    screenshotHotkey: initialScreenshotHotkey,
    screenshotFullHotkey: initialScreenshotFullHotkey,
    quickPasteEnabled,
    setQuickPasteEnabled,
    quickPasteHotkey: initialQuickPasteHotkey,
    quickPasteRenderer,
    quickPasteLayout,
    appSettings,
    ocrEnabled,
    setOcrEnabled,
    saveAppSetting,
}: ToolsCaptureSectionProps) => {

    const [controller] = useState(() => createToolSettings<OcrEngineInfo>({
        screenshot_hotkey: initialScreenshotHotkey,
        screenshot_full_hotkey: initialScreenshotFullHotkey,
        quick_paste_hotkey: initialQuickPasteHotkey,
    }));
    const state = useSyncExternalStore(controller.subscribe, controller.getSnapshot);
    const screenshotHotkey = state.hotkeys.screenshot_hotkey;
    const screenshotFullHotkey = state.hotkeys.screenshot_full_hotkey;
    const quickPasteHotkey = state.hotkeys.quick_paste_hotkey;
    const [isRecordingScreenshot, setIsRecordingScreenshot] = useState(false);
    const [isRecordingScreenshotFull, setIsRecordingScreenshotFull] = useState(false);
    const [isRecordingQuickPaste, setIsRecordingQuickPaste] = useState(false);
    const ocrEngineInfo = state.ocr.info;
    const ocrLoading = state.ocr.loading;
    const ocrLoadFailed = state.ocr.failed;
    const panelSaving = state.panelSaving;
    const hotkeyError = state.hotkeyFailed ? t("hotkey_unavailable") : null;
    const { report, desktopInteractions, portalShortcuts, foregroundClipboard } = usePlatformCapabilities();
    const quickCopy = Boolean(report?.native_wayland && (report.write.availability.status === "available" || foregroundClipboard));
    const screenshotHint = report?.native_wayland
        ? waylandScreenshotHint(report) ?? (quickCopy ? null : "wayland_screenshot_delivery_unavailable")
        : null;
    const portalScreenshot = report?.native_wayland === true && screenshotHint === null;
    const screenshotAvailable = desktopInteractions || portalScreenshot;
    const quickPasteEdgeDocking = desktopInteractions || report?.quick_paste_edge_docking === true;
    const captureError = state.capture.error === null ? null : t("screenshot_failed") + ": " + state.capture.error;
    const capturing = state.capture.busy;
    const openingQuickPaste = state.quickPaste.busy;
    const quickPasteError = state.quickPaste.error !== null;

    const captureNow = (command: "show_region_selector" | "capture_full_screen") => {
        const stamp = getMainPageStamp();
        const host = getMainSettingsInstance();
        void controller.launch(command === "show_region_selector" ? "region" : "screen", {
            isCurrent() {
                if (getMainSettingsInstance() !== host) return false;
                const current = getMainPageStamp();
                return !stamp || (current?.instanceId === stamp.instanceId && current.epoch === stamp.epoch);
            },
            async start() {
                if (!stamp) throw new Error("PrivacyStateUnavailable");
                await invoke(command, { expectedHostInstanceId: stamp.instanceId, expectedEpoch: stamp.epoch });
            },
        });
    };
    const openQuickPaste = () => {
        const host = getMainSettingsInstance();
        void controller.launch("quickPaste", {
            isCurrent: () => getMainSettingsInstance() === host,
            start: () => invoke("show_quick_paste"),
        });
    };
    const panelPorts = (): Parameters<typeof controller.changeEnabled>[2] | null => {
        const host = getMainSettingsInstance();
        const access = captureSettingsAccess();
        if (!host || !access) return null;
        return {
            isCurrent: () => getMainSettingsInstance() === host && access.isCurrent(),
            save: saveAppSetting,
            publishEnabled(key, enabled) {
                if (key === "screenshot_enabled") setScreenshotEnabled(enabled);
                else setQuickPasteEnabled(enabled);
            },
            report: error => console.error("Failed to change tool settings:", error),
        };
    };
    const savePanelEnabled = (key: Parameters<typeof controller.changeEnabled>[0], enabled: boolean) => {
        const ports = panelPorts();
        if (ports) void controller.changeEnabled(key, enabled, ports);
    };
    const savePanelHotkey = (key: Parameters<typeof controller.changeHotkey>[0], hotkey: string) => {
        const ports = panelPorts();
        if (ports) void controller.changeHotkey(key, hotkey, ports);
    };

    const refreshOcrEngineInfo = useCallback((forceRefresh = false) => {
        void controller.refreshOcr(() => loadOcrEngineInfo(forceRefresh),
            error => console.error("Failed to query OCR engine availability:", error));
    }, [controller]);

    useEffect(() => {
        refreshOcrEngineInfo();
        return () => controller.retire();
    }, [controller, refreshOcrEngineInfo]);
    useEffect(() => controller.syncHotkey("screenshot_hotkey", initialScreenshotHotkey), [controller, initialScreenshotHotkey]);
    useEffect(() => controller.syncHotkey("screenshot_full_hotkey", initialScreenshotFullHotkey), [controller, initialScreenshotFullHotkey]);
    useEffect(() => controller.syncHotkey("quick_paste_hotkey", initialQuickPasteHotkey), [controller, initialQuickPasteHotkey]);

    return (
        <>
            <CaptureSettingsHeading label={t("capture_settings")} />
            {screenshotHint && <p className="settings-description">{t(screenshotHint)}</p>}
            {screenshotAvailable && <>
            <div className="setting-item">
                <LabelWithHint label={t("screenshot_enabled")} hintKey="screenshot_enabled" />
                <SettingsToggle aria-label={t("screenshot_enabled")} checked={screenshotEnabled} disabled={panelSaving} onChange={(e) => { void savePanelEnabled("screenshot_enabled", e.target.checked); }} />
            </div>
            {screenshotEnabled && <>
                {(desktopInteractions || portalShortcuts) && <>
                    <HotkeyRecorder t={t} labelKey="screenshot_hotkey" hotkey={screenshotHotkey} recording={isRecordingScreenshot} setRecording={setIsRecordingScreenshot} disabled={panelSaving} onHotkeyChange={value => { void savePanelHotkey("screenshot_hotkey", value); }} />
                    <HotkeyRecorder t={t} labelKey="screenshot_full_hotkey" hotkey={screenshotFullHotkey} recording={isRecordingScreenshotFull} setRecording={setIsRecordingScreenshotFull} disabled={panelSaving} onHotkeyChange={value => { void savePanelHotkey("screenshot_full_hotkey", value); }} />
                </>}
                {portalScreenshot && !portalShortcuts && <p className="settings-description">
                    {t("wayland_screenshot_launchers").replace("{full}", "dezirclip --screenshot").replace("{region}", "dezirclip --screenshot-region")}
                </p>}
                <CaptureSettingsActions label={t("capture_now")} region={t("capture_region_now")} full={t("capture_full_now")}
                    disabled={capturing} error={captureError} onRegion={() => void captureNow("show_region_selector")}
                    onFull={() => void captureNow("capture_full_screen")} />
            </>}
            </>}
            <NativeFeatureBoundary t={t} available={quickCopy}>
            <div className="setting-item">
                <LabelWithHint label={t("quick_paste_enabled")} hintKey="quick_paste_enabled" />
                <SettingsToggle aria-label={t("quick_paste_enabled")} checked={quickPasteEnabled} disabled={panelSaving} onChange={(e) => { void savePanelEnabled("quick_paste_enabled", e.target.checked); }} />
            </div>
            {quickPasteEnabled && (desktopInteractions || portalShortcuts) && <HotkeyRecorder t={t} labelKey="quick_paste_hotkey_label" hotkey={quickPasteHotkey} recording={isRecordingQuickPaste} setRecording={setIsRecordingQuickPaste} disabled={panelSaving} onHotkeyChange={value => { void savePanelHotkey("quick_paste_hotkey", value); }} />}
            {quickPasteEnabled && quickCopy && !portalShortcuts && <p className="settings-description">
                {t("wayland_quick_paste_launcher").replace("{command}", "dezirclip --quick-paste")}
            </p>}
            {hotkeyError && <p role="alert" className="hotkey-recording-error">{hotkeyError}</p>}
            {quickPasteEnabled && quickCopy && <SettingsField className="settings-capture-actions" detail>
                <button type="button" className="btn-icon settings-action" disabled={openingQuickPaste} onClick={() => void openQuickPaste()}>
                    {t("open_quick_paste")}
                </button>
                {quickPasteError && <p role="alert" className="settings-description">{t("quick_paste_open_failed")}</p>}
            </SettingsField>}
            {quickPasteEnabled && desktopInteractions && <QuickPasteRendererSetting t={t} renderer={quickPasteRenderer} />}
            {quickPasteEnabled && <div className="setting-item">
                <span className="item-label">{t(quickPasteLayoutSetting.labelKey)}</span>
                <SettingsChoices label={t(quickPasteLayoutSetting.labelKey)} value={quickPasteLayout}
                    options={quickPasteLayoutSetting.values.map(value => ({ value, label: t(quickPasteLayoutSetting.optionLabelKeys[value]) }))}
                    onChange={value => { void saveAppSetting(quickPasteLayoutSetting.key.slice("app.".length), value); }} />
            </div>}
            {quickPasteEnabled && quickPasteLayout === "ring" &&
                [{ key: "quick_paste_full_sectors", max: 12, fallback: 8 },
                 { key: "quick_paste_half_sectors", max: 8, fallback: 5 }]
                .filter(({ key }) => key !== "quick_paste_half_sectors" || quickPasteEdgeDocking)
                .map(({ key, max, fallback }) => {
                    const options = Array.from({ length: max - 2 }, (_, index) => {
                        const value = String(index + 3);
                        return { value, label: value };
                    });
                    const value = appSettings[`app.${key}`];
                    return <div className="setting-item" key={key}>
                        <span className="item-label">{t(key)}</span>
                        <SettingsChoices label={t(key)} value={options.some(item => item.value === value) ? value : String(fallback)}
                            options={options} onChange={next => { void saveAppSetting(key, next); }} />
                    </div>;
                 })}
            </NativeFeatureBoundary>
            <div className="setting-item">
                <LabelWithHint label={t("ocr_enabled")} hintKey="ocr_enabled" />
                <SettingsToggle aria-label={t("ocr_enabled")} checked={ocrEnabled}
                    onChange={(e) => { setOcrEnabled(e.target.checked); saveAppSetting("ocr_enabled", String(e.target.checked)); }} />
            </div>
            <CaptureEngineStatus label={t("ocr_status_label")} available={!ocrLoadFailed && Boolean(ocrEngineInfo?.available)}
                status={ocrLoadFailed ? t("ocr_engine_check_failed") : ocrEngineInfo
                    ? `${ocrEngineInfo.engine_name} (${t(ocrEngineInfo.available ? "ocr_engine_available" : "ocr_engine_unavailable")})`
                    : t("common_loading")}
                retry={ocrLoading ? t("processing") : t("common_retry")} disabled={ocrLoading} onRetry={() => refreshOcrEngineInfo(true)} />
        </>
    );
};

export default ToolsCaptureSection;

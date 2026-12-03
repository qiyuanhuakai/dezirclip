import { SettingsToggle } from "@deziro/ui-react/components/SettingsToggle";
import { SettingsChoices } from "@deziro/ui-react/components/SettingsChoices";
import { SettingsField } from "@deziro/ui-react/components/SettingsField";
import { CaptureEngineStatus, CaptureSettingsActions, CaptureSettingsHeading } from "@deziro/ui-react/components/SettingsCapture";
import NativeFeatureBoundary from "../NativeFeatureBoundary";
import { useCallback, useEffect, useState, type ComponentType, type ReactNode } from "react";
import { invoke } from "../../../../shared/lib/desktopInvoke";
import { getMainPageStamp } from "../../../../shared/lib/privacySession";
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
    const [screenshotHotkey, setScreenshotHotkey] = useState(initialScreenshotHotkey);
    const [screenshotFullHotkey, setScreenshotFullHotkey] = useState(initialScreenshotFullHotkey);
    const [quickPasteHotkey, setQuickPasteHotkey] = useState(initialQuickPasteHotkey);
    const [isRecordingScreenshot, setIsRecordingScreenshot] = useState(false);
    const [isRecordingScreenshotFull, setIsRecordingScreenshotFull] = useState(false);
    const [isRecordingQuickPaste, setIsRecordingQuickPaste] = useState(false);
    const [ocrEngineInfo, setOcrEngineInfo] = useState<OcrEngineInfo | null>(null);
    const [ocrLoading, setOcrLoading] = useState(false);
    const [ocrLoadFailed, setOcrLoadFailed] = useState(false);
    const [panelSaving, setPanelSaving] = useState(false);
    const [hotkeyError, setHotkeyError] = useState<string | null>(null);
    const { report, desktopInteractions, portalShortcuts, foregroundClipboard } = usePlatformCapabilities();
    const quickCopy = Boolean(report?.native_wayland && (report.write.availability.status === "available" || foregroundClipboard));
    const screenshotHint = report?.native_wayland
        ? waylandScreenshotHint(report) ?? (quickCopy ? null : "wayland_screenshot_delivery_unavailable")
        : null;
    const portalScreenshot = report?.native_wayland === true && screenshotHint === null;
    const screenshotAvailable = desktopInteractions || portalScreenshot;
    const quickPasteEdgeDocking = desktopInteractions || report?.quick_paste_edge_docking === true;
    const [captureError, setCaptureError] = useState<string | null>(null);
    const [capturing, setCapturing] = useState(false);
    const [openingQuickPaste, setOpeningQuickPaste] = useState(false);
    const [quickPasteError, setQuickPasteError] = useState(false);
    const captureNow = async (command: "show_region_selector" | "capture_full_screen") => {
        setCapturing(true);
        setCaptureError(null);
        try {
            const stamp = getMainPageStamp();
            if (!stamp) throw new Error("PrivacyStateUnavailable");
            await invoke(command, { expectedHostInstanceId: stamp.instanceId, expectedEpoch: stamp.epoch });
        } catch (error) {
            setCaptureError(`${t("screenshot_failed")}: ${String(error)}`);
        } finally {
            setCapturing(false);
        }
    };
    const openQuickPaste = async () => {
        setOpeningQuickPaste(true);
        setQuickPasteError(false);
        try {
            await invoke("show_quick_paste");
        } catch {
            setQuickPasteError(true);
        } finally {
            setOpeningQuickPaste(false);
        }
    };
    const savePanelEnabled = async (key: string, enabled: boolean, apply: (value: boolean) => void) => {
        setPanelSaving(true);
        try {
            if (await saveAppSetting(key, String(enabled)) !== false) apply(enabled);
        } finally { setPanelSaving(false); }
    };

    const refreshOcrEngineInfo = useCallback((forceRefresh = false) => {
        setOcrLoading(true);
        setOcrLoadFailed(false);
        loadOcrEngineInfo(forceRefresh)
            .then(setOcrEngineInfo)
            .catch((err) => {
                setOcrLoadFailed(true);
                console.error("Failed to query OCR engine availability:", err);
            })
            .finally(() => setOcrLoading(false));
    }, []);

    useEffect(() => {
        refreshOcrEngineInfo();
    }, [refreshOcrEngineInfo]);
    useEffect(() => setScreenshotHotkey(initialScreenshotHotkey), [initialScreenshotHotkey]);
    useEffect(() => setScreenshotFullHotkey(initialScreenshotFullHotkey), [initialScreenshotFullHotkey]);
    useEffect(() => setQuickPasteHotkey(initialQuickPasteHotkey), [initialQuickPasteHotkey]);

    const savePanelHotkey = useCallback(async (key: string, value: string, apply: (value: string) => void) => {
        setPanelSaving(true);
        setHotkeyError(null);
        try {
            if (await saveAppSetting(key, value) !== false) apply(value);
            else setHotkeyError(t("hotkey_unavailable"));
        } finally { setPanelSaving(false); }
    }, [saveAppSetting, t]);

    return (
        <>
            <CaptureSettingsHeading label={t("capture_settings")} />
            {screenshotHint && <p className="settings-description">{t(screenshotHint)}</p>}
            {screenshotAvailable && <>
            <div className="setting-item">
                <LabelWithHint label={t("screenshot_enabled")} hintKey="screenshot_enabled" />
                <SettingsToggle aria-label={t("screenshot_enabled")} checked={screenshotEnabled} disabled={panelSaving} onChange={(e) => { void savePanelEnabled("screenshot_enabled", e.target.checked, setScreenshotEnabled); }} />
            </div>
            {screenshotEnabled && <>
                {(desktopInteractions || portalShortcuts) && <>
                    <HotkeyRecorder t={t} labelKey="screenshot_hotkey" hotkey={screenshotHotkey} recording={isRecordingScreenshot} setRecording={setIsRecordingScreenshot} disabled={panelSaving} onHotkeyChange={value => { void savePanelHotkey("screenshot_hotkey", value, setScreenshotHotkey); }} />
                    <HotkeyRecorder t={t} labelKey="screenshot_full_hotkey" hotkey={screenshotFullHotkey} recording={isRecordingScreenshotFull} setRecording={setIsRecordingScreenshotFull} disabled={panelSaving} onHotkeyChange={value => { void savePanelHotkey("screenshot_full_hotkey", value, setScreenshotFullHotkey); }} />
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
                <SettingsToggle aria-label={t("quick_paste_enabled")} checked={quickPasteEnabled} disabled={panelSaving} onChange={(e) => { void savePanelEnabled("quick_paste_enabled", e.target.checked, setQuickPasteEnabled); }} />
            </div>
            {quickPasteEnabled && (desktopInteractions || portalShortcuts) && <HotkeyRecorder t={t} labelKey="quick_paste_hotkey_label" hotkey={quickPasteHotkey} recording={isRecordingQuickPaste} setRecording={setIsRecordingQuickPaste} disabled={panelSaving} onHotkeyChange={value => { void savePanelHotkey("quick_paste_hotkey", value, setQuickPasteHotkey); }} />}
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
                <SettingsToggle checked={ocrEnabled} onChange={(e) => { setOcrEnabled(e.target.checked); saveAppSetting("ocr_enabled", String(e.target.checked)); }} />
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

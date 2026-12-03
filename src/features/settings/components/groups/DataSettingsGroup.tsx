import { createBackupRestore } from "../../controller/backupRestore";
import { createProfileMoveController } from "../../controller/profileMove";
import { SettingsVisibility } from "../../hooks/settingsVisibility";
import { displayPath } from "../../utils/displayPath";
import { useContext, useEffect, useLayoutEffect, useState, useSyncExternalStore } from "react";
import { ask, message, open, save } from "../../../../shared/desktop/dialog";
import { invoke } from "../../../../shared/lib/desktopInvoke";
import { desktopProfile } from "../../../../shared/desktop/profile";
import { ChevronDown, ChevronRight } from "lucide-react";
import { SettingsDataPath, SettingsDataAction } from "@deziro/ui-react/components/SettingsData";
import { BackupActions, BackupChoices, BackupDialog, BackupField, BackupPreview, BackupReplaceConfirmation } from "@deziro/ui-react/components/BackupDialog";

import { beginPrivacyAccess, getMainPageStamp, subscribePrivacyInvalidation } from "../../../../shared/lib/privacySession";
import { usePrivacySession } from "../../../../shared/hooks/usePrivacySession";

interface DataSettingsGroupProps {
    t: (key: string) => string;
    collapsed: boolean;
    onToggle: () => void;
    dataPath: string;
}

interface ExportModalProps {
    t: (key: string) => string;
    onClose: () => void;
    onComplete: () => void;
}

interface ImportModalProps {
    t: (key: string) => string;
    onClose: () => void;
    onComplete: (receipt: BackupImportReceipt) => void;
}

type BackupImportReceipt = { imported: number; skipped: number };

interface BackupInspection {
    encrypted: boolean;
    source_sha256?: string;
    entries: Array<{ content: string }>;
}

const ExportModal = ({ t, onClose, onComplete }: ExportModalProps) => {
    const [format, setFormat] = useState<"json" | "encrypted">("json");
    const [passphrase, setPassphrase] = useState("");
    const [passphraseConfirm, setPassphraseConfirm] = useState("");
    const [filePath, setFilePath] = useState("");
    const [passphraseError, setPassphraseError] = useState("");
    const [passphraseMismatchError, setPassphraseMismatchError] = useState("");
    const [exporting, setExporting] = useState(false);
    const [picking, setPicking] = useState(false);
    const [failure, setFailure] = useState("");

    const handleBrowse = async () => {
        setPicking(true);
        setFailure("");
        try {
            const path = await save({
                defaultPath: format === "json" ? "clipboard-export.json" : "clipboard-export.dzc",
                filters: format === "json"
                    ? [{ name: "JSON", extensions: ["json"] }]
                    : [{ name: "Encrypted Backup", extensions: ["dzc"] }],
            });
            if (path) setFilePath(path);
        } catch {
            setFailure(t("native_backup_picker_failed"));
        } finally {
            setPicking(false);
        }
    };

    const validate = (): boolean => {
        let valid = true;
        setPassphraseError("");
        setPassphraseMismatchError("");

        if (format === "encrypted") {
            if (Array.from(passphrase).length < 12) {
                setPassphraseError(t("data.export.passphrase_too_short"));
                valid = false;
            }
            if (passphrase !== passphraseConfirm) {
                setPassphraseMismatchError(t("data.export.passphrase_mismatch"));
                valid = false;
            }
        }
        return valid;
    };

    const handleExport = async () => {
        if (!validate() || !filePath) return;
        const access = beginPrivacyAccess("list");
        if (!access) {
            setFailure(t("native_backup_export_failed"));
            return;
        }
        setExporting(true);
        setFailure("");
        try {
            await invoke("export_to_file", {
                path: filePath,
                format,
                passphrase: format === "encrypted" ? passphrase : undefined,
                expectedEpoch: access.epoch,
            });
            if (access.isCurrent()) {
                onComplete();
                onClose();
            }
        } catch {
            setFailure(t("native_backup_export_failed"));
        } finally {
            setExporting(false);
        }
    };

    const busy = exporting || picking;
    const close = () => { if (!busy) onClose(); };
    return <BackupDialog title={t("data.export.title")} busy={busy} onClose={close}
        footer={<BackupActions cancel={t("cancel")} submit={t(busy ? "processing" : "data.export.title")}
            busy={busy} disabled={!filePath} onCancel={close} onSubmit={handleExport} />}>
        <BackupChoices label={t("data.export.choose_format")} value={format}
            options={[{ value: "json", label: t("data.export.json") }, { value: "encrypted", label: t("data.export.encrypted") }]}
            disabled={busy} onChange={next => {
                setFormat(next);
                setFilePath("");
                setPassphrase("");
                setPassphraseConfirm("");
                setPassphraseError("");
                setPassphraseMismatchError("");
                setFailure("");
            }} />
        {format === "encrypted" && <>
            <BackupField label={t("data.export.passphrase_prompt")} type="password" value={passphrase}
                onChange={e => setPassphrase(e.target.value)} placeholder="••••••••••••" autoComplete="new-password"
                disabled={busy} error={passphraseError} />
            <BackupField label={t("data.export.confirm_passphrase")} type="password" value={passphraseConfirm}
                onChange={e => setPassphraseConfirm(e.target.value)} placeholder="••••••••••••" autoComplete="new-password"
                disabled={busy} error={passphraseMismatchError} />
        </>}
        <BackupField label={t("data_path")} value={filePath} readOnly title={filePath}
            browse={t("browse_file")} onBrowse={handleBrowse} disabled={busy} />
        {failure && <p className="data-error" role="alert">{failure}</p>}
    </BackupDialog>;
};

const ImportModal = ({ t, onClose, onComplete }: ImportModalProps) => {
    const [mode, setMode] = useState<"merge" | "replace">("merge");
    const [replaceConfirmed, setReplaceConfirmed] = useState(false);
    const [filePath, setFilePath] = useState("");
    const [format, setFormat] = useState<"json" | "encrypted" | null>(null);
    const [passphrase, setPassphrase] = useState("");
    const [importing, setImporting] = useState(false);
    const [picking, setPicking] = useState(false);
    const [failure, setFailure] = useState("");
    const [passphraseError, setPassphraseError] = useState("");
    const [previewEntries, setPreviewEntries] = useState<Array<{ content: string }>>([]);

    const [restore] = useState(createBackupRestore);
    useEffect(() => {
        const unsubscribe = subscribePrivacyInvalidation(scope => {
            setPreviewEntries([]);
            if (scope === "all") {
                restore.clear();
                setFilePath("");
                setFormat(null);
                setReplaceConfirmed(false);
                setPassphrase("");
                setPassphraseError("");
                setFailure("");
            }
        });
        return () => { restore.clear(); unsubscribe(); };
    }, [restore]);

    const handleBrowse = async () => {
        const access = beginPrivacyAccess("list");
        const stamp = getMainPageStamp();
        if (!access || !stamp || stamp.epoch !== access.epoch) {
            setFailure(t("native_backup_preview_failed"));
            return;
        }
        const authority = {
            expectedHostInstanceId: stamp.instanceId,
            expectedEpoch: access.epoch,
            isCurrent: () => access.isCurrent() && getMainPageStamp()?.instanceId === stamp.instanceId,
        };
        const request = restore.beginPicker();
        setPicking(true);
        try {
            const path = await open({ title: t("data.import.title"), multiple: false,
                filters: [{ name: "Backup", extensions: ["json", "dzc", "tiez"] }] });
            if (!path) return;
            const source = restore.select(request, path, authority);
            if (!source) return;
            setFilePath(path);
            setFormat(null);
            setFailure("");
            setReplaceConfirmed(false);
            setPreviewEntries([]);
            setPassphrase("");
            setPassphraseError("");

            try {
                const previewAccess = beginPrivacyAccess();
                const inspection = await invoke<BackupInspection>("inspect_backup_file", {
                    path, expectedEpoch: authority.expectedEpoch, expectedHostInstanceId: authority.expectedHostInstanceId,
                });
                if (!restore.pickerIsCurrent(request) || !restore.acceptInspection(source, inspection.source_sha256)) return;
                setFormat(inspection.encrypted ? "encrypted" : "json");
                if (previewAccess?.isCurrent()) setPreviewEntries(inspection.entries);
            } catch {
                if (restore.pickerIsCurrent(request) && authority.isCurrent()) setFailure(t("native_backup_preview_failed"));
            }
        } catch {
            if (restore.pickerIsCurrent(request) && authority.isCurrent()) setFailure(t("native_backup_picker_failed"));
        } finally {
            setPicking(false);
        }
    };

    const sourceBound = restore.sourceBound();
    const canSubmit = Boolean(filePath && format && (mode !== "replace" || (sourceBound && replaceConfirmed)));
    const handleImport = async () => {
        if (!canSubmit) return;
        if (format === "encrypted" && !passphrase) {
            setPassphraseError(t("native_backup_password_required"));
            return;
        }
        const source = restore.beginImport(mode);
        if (!source) {
            setFailure(t("native_backup_import_failed"));
            return;
        }
        setPassphraseError("");
        setFailure("");
        setImporting(true);
        try {
            const receipt = await invoke<BackupImportReceipt>("import_from_file", {
                ...source,
                mode,
                passphrase: format === "encrypted" ? passphrase : undefined,
            });
            if (restore.finishImport()) {
                onComplete(receipt);
                onClose();
            }
        } catch (reason) {
            if (restore.finishImport()) {
                const errorCode = reason instanceof Error ? reason.message : reason;
                if (errorCode === "BackupSourceChanged" || errorCode === "backup_source_changed") {
                    restore.clear();
                    setFormat(null);
                    setReplaceConfirmed(false);
                    setPreviewEntries([]);
                    setPassphrase("");
                    setFailure(t("native_backup_source_changed"));
                } else {
                    setFailure(t("native_backup_import_failed"));
                }
            }
        } finally {
            setImporting(false);
        }
    };

    const busy = picking || importing;
    const close = () => { if (!busy) onClose(); };
    return <BackupDialog title={t("data.import.title")} busy={busy} onClose={close}
        footer={<BackupActions cancel={t("cancel")} submit={t(busy ? "processing" : "data.import.title")}
            busy={busy} disabled={!canSubmit} onCancel={close} onSubmit={handleImport} />}>
        <BackupChoices label={t("data.import.mode")} value={mode}
            options={[{ value: "merge", label: t("data.import.merge") }, { value: "replace", label: t("data.import.replace") }]}
            disabled={busy} onChange={next => {
                setMode(next);
                setReplaceConfirmed(false);
                if (format) setFailure("");
            }} />
        {mode === "replace" && <BackupReplaceConfirmation label={t("native_backup_replace_confirm")}
            checked={replaceConfirmed} disabled={busy || !sourceBound} onChange={setReplaceConfirmed} />}
        {mode === "replace" && format && !sourceBound &&
            <p className="data-error" role="status">{t("native_backup_source_unverified")}</p>}
        <BackupField label={t("data_path")} value={filePath} readOnly title={filePath}
            browse={t("browse_file")} onBrowse={handleBrowse} disabled={busy} />
        {format === "encrypted" && <BackupField label={t("data.import.passphrase_prompt")} type="password"
            value={passphrase} onChange={e => setPassphrase(e.target.value)} placeholder="••••••••••••"
            autoComplete="off" disabled={busy} error={passphraseError} />}
        {previewEntries.length > 0 &&
            <BackupPreview label={t("data.import.preview")} entries={previewEntries.map(entry => entry.content)} />}
        {failure && <p className="data-error" role="alert">{failure}</p>}
    </BackupDialog>;
};

const DataSettingsGroup = ({ t, collapsed, onToggle, dataPath }: DataSettingsGroupProps) => {
    const [backupDialog, setBackupDialog] = useState<"export" | "import" | null>(null);
    const [completed, setCompleted] = useState<"export" | BackupImportReceipt | null>(null);
    const [profile] = useState(() => createProfileMoveController({
        pending: () => invoke("get_pending_data_move"),
        move: (newPath, { expectedHostInstanceId, expectedEpoch }) =>
            invoke("set_data_path", { newPath, expectedHostInstanceId, expectedEpoch }),
        restart: () => invoke("relaunch"),
        openFolder: desktopProfile.openDataFolder,
    }));
    const { checking, busy, receipt, error } = useSyncExternalStore(profile.subscribe, profile.getSnapshot);
    const visible = useContext(SettingsVisibility) && !collapsed;
    const privacy = usePrivacySession();
    const privateSession = privacy.snapshot?.session.active === true;
    const profileLocked = checking || busy || receipt !== null;
    const backupDisabled = privacy.phase !== "ready" || privateSession || profileLocked;
    let profileError = "";
    switch (error?.kind) {
        case "picker": profileError = t("native_profile_picker_failed"); break;
        case "move": profileError = t("data_move_failed").replace("{e}", error.detail); break;
        case "restart": profileError = t("data_move_retry") + " " + error.detail; break;
        case "open": profileError = t("native_profile_open_failed"); break;
    }
    let completionText = "";
    if (completed === "export") completionText = t("data.export.success");
    else if (completed) {
        completionText = completed.skipped > 0
            ? t("data.import.result").replace("{imported}", String(completed.imported)).replace("{skipped}", String(completed.skipped))
            : t("data.import.success");
    }
    useEffect(profile.loadPending, [profile]);
    useLayoutEffect(() => {
        if (!visible) return;
        return profile.cancelSelection;
    }, [profile, visible]);
    useEffect(() => {
        if (privateSession) setBackupDialog(null);
    }, [privateSession]);

    const openBackup = (mode: "export" | "import") => {
        setCompleted(null);
        setBackupDialog(mode);
    };

    const changeDirectory = () => {
        const access = beginPrivacyAccess("list");
        const stamp = getMainPageStamp();
        if (!visible || backupDialog || !access || !stamp || stamp.sessionActive || stamp.epoch !== access.epoch) return;
        const title = t("change_data_path");
        void profile.change(dataPath, {
            expectedHostInstanceId: stamp.instanceId,
            expectedEpoch: access.epoch,
            isCurrent: () => {
                const current = getMainPageStamp();
                return access.isCurrent() && current?.instanceId === stamp.instanceId &&
                    current.epoch === access.epoch && !current.sessionActive;
            },
        }, {
            select: defaultPath => open({ directory: true, multiple: false, title, defaultPath }),
            confirm: path => ask(t("data_move_confirm").replace("{path}", displayPath(path)), {
                title, kind: "warning", okLabel: t("confirm"), cancelLabel: t("cancel"),
            }),
            moved: async ({ reconnect }) => {
                await message(t(reconnect ? "data_move_reconnect" : "data_move_success"),
                    { title: t("notice"), kind: "info" });
            },
        });
    };

    return (
        <div className={`settings-group ${collapsed ? "collapsed" : ""}`}>
            <div className="group-header" onClick={onToggle}>
                <h3 style={{ margin: 0 }}>{t("data_management")}</h3>
                {collapsed ? <ChevronRight size={16} /> : <ChevronDown size={16} />}
            </div>
            {!collapsed && (
                <div className="group-content">
                    <SettingsDataPath label={t("data_path")} path={displayPath(receipt?.path ?? dataPath)}>
                        {receipt ? (
                            <SettingsDataAction disabled={busy} onClick={profile.retryRestart}>
                                {t("common_retry")}
                            </SettingsDataAction>
                        ) : <>
                            <SettingsDataAction disabled={!dataPath || backupDisabled || backupDialog !== null}
                                onClick={changeDirectory}>
                                {t("change_app")}
                            </SettingsDataAction>
                            <SettingsDataAction disabled={!dataPath || checking || busy} onClick={profile.openFolder}>
                                {t("open_folder")}
                            </SettingsDataAction>
                        </>}
                    </SettingsDataPath>
                    {busy && <p className="settings-value" role="status">{t("processing")}</p>}
                    {receipt && !busy && !profileError &&
                        <p className="settings-value" role="status">{t("data_move_retry")}</p>}
                    {profileError && <p className="data-error" role="alert">{profileError}</p>}

                    <div className="data-actions-row">
                        <SettingsDataAction icon="export" disabled={backupDisabled}
                            onClick={() => openBackup("export")}
                        >
                            {t("data.export.title")}
                        </SettingsDataAction>
                        <SettingsDataAction icon="import" disabled={backupDisabled}
                            onClick={() => openBackup("import")}
                        >
                            {t("data.import.title")}
                        </SettingsDataAction>
                    </div>
                    {privateSession && <p className="settings-value">{t("native_backup_private")}</p>}
                    {completionText && <p className="settings-value" role="status">{completionText}</p>}
                </div>
            )}

            {backupDialog === "export" && (
                <ExportModal t={t} onClose={() => setBackupDialog(null)} onComplete={() => setCompleted("export")} />
            )}
            {backupDialog === "import" && (
                <ImportModal t={t} onClose={() => setBackupDialog(null)} onComplete={setCompleted} />
            )}
        </div>
    );
};

export default DataSettingsGroup;

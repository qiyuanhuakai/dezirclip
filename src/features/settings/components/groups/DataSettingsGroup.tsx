import { createBackupExport } from "../../controller/backupExport";
import { createBackupRestore, type BackupImportReceipt, type BackupInspection } from "../../controller/backupRestore";
import { createProfileMoveController } from "../../controller/profileMove";
import { SettingsVisibility } from "../../hooks/settingsVisibility";
import { SettingsTheme } from "../../hooks/settingsTheme";
import { displayPath } from "../../utils/displayPath";
import { useContext, useEffect, useLayoutEffect, useRef, useState, useSyncExternalStore, type ReactNode } from "react";
import { Download, Upload } from "lucide-react";
import { ask, message, open, save } from "../../../../shared/desktop/dialog";
import { requestMainEditorFocus } from "../../../../shared/lib/focus";
import { invoke } from "../../../../shared/lib/desktopInvoke";
import { desktopProfile } from "../../../../shared/desktop/profile";
import { resolveBuiltinTheme } from "../../../../shared/lib/themeRuntime";
import { SettingsSectionCard } from "../SettingsSectionCard";
import { Button, type ButtonProps } from "@deziro/ui-react/controls";
import { DialogActions, DialogView, type DialogActionsProps } from "@deziro/ui-react/dialog";
import { BackupChoices, BackupField, BackupPreview, BackupReplaceConfirmation } from "../BackupFields";

import { beginPrivacyAccess, getMainPageStamp, getPrivacyHostInstance, subscribePrivacyInvalidation } from "../../../../shared/lib/privacySession";
import { usePrivacySession } from "../../../../shared/hooks/usePrivacySession";

interface DataSettingsGroupProps {
    t: (key: string) => string;
    collapsed: boolean;
    onToggle?: () => void;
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

function DataAction({ icon, children, ...props }: ButtonProps & { icon?: "export" | "import" }) {
    const themed = useContext(SettingsTheme);
    return <Button className={themed ? "settings-data-action" : "btn-icon btn-icon-data-action"} {...props}>
        {icon === "export" && <Download size={14} aria-hidden="true" />}
        {icon === "import" && <Upload size={14} aria-hidden="true" />}
        <span>{children}</span>
    </Button>;
}

function BackupDialog({ title, busy, onClose, actions, children }: {
    title: string; busy: boolean; onClose: () => void;
    actions: Omit<DialogActionsProps, "busy" | "classes">;
    children: ReactNode;
}) {
    const selection = useContext(SettingsTheme);
    const theme = selection ? resolveBuiltinTheme(selection) : undefined;
    const appearance = theme === "macos" ? "sheet" : theme === "liquid-glass" ? "glass" : theme ? "plain" : undefined;
    const heading = useRef<HTMLHeadingElement>(null);

    return <DialogView className="data-modal-overlay" data-backup-appearance={appearance}
        initialFocus={heading} busy={busy} dismissOnBackdrop onDismiss={onClose}>
        {titleId => <div className="data-modal-content">
            <h2 ref={heading} className="data-modal-title" id={titleId} tabIndex={-1}>{title}</h2>
            <div className="data-modal-body">{children}</div>
            <DialogActions {...actions} busy={busy}
                classes={{ root: "data-modal-actions", cancel: "data-btn data-btn-cancel", confirm: "data-btn data-btn-primary" }} />
        </div>}
    </DialogView>;
}

const ExportModal = ({ t, onClose, onComplete }: ExportModalProps) => {
    const [exporter] = useState(() => {
        const access = beginPrivacyAccess("list");
        const hostInstanceId = getPrivacyHostInstance();
        return createBackupExport(access && hostInstanceId ? {
            hostInstanceId,
            epoch: access.epoch,
            isCurrent: () => getPrivacyHostInstance() === hostInstanceId && access.isCurrent(),
        } : null);
    });
    const view = useSyncExternalStore(exporter.subscribe, exporter.getSnapshot);
    useEffect(() => {
        const unsubscribe = subscribePrivacyInvalidation(scope => {
            if (scope === "all") exporter.retire();
        });
        return () => {
            unsubscribe();
            exporter.retire();
        };
    }, [exporter]);

    const handleBrowse = () => exporter.choose(format => save({
        defaultPath: format === "json" ? "clipboard-export.json" : "clipboard-export.dzc",
        filters: format === "json"
            ? [{ name: "JSON", extensions: ["json"] }]
            : [{ name: "Encrypted Backup", extensions: ["dzc"] }],
    }));
    const handleExport = async () => {
        if (await exporter.submit(request => invoke<void>("export_to_file", request))) {
            onComplete();
            onClose();
        }
    };

    const busy = view.status !== "idle";
    const close = () => { if (!busy) onClose(); };
    return <BackupDialog title={t("data.export.title")} busy={busy} onClose={close}
        actions={{ cancelLabel: t("cancel"), confirmLabel: t(busy ? "processing" : "data.export.title"),
            confirmDisabled: !view.filePath, onCancel: close, onConfirm: handleExport }}>
        <BackupChoices label={t("data.export.choose_format")} value={view.format}
            options={[{ value: "json", label: t("data.export.json") }, { value: "encrypted", label: t("data.export.encrypted") }]}
            disabled={busy} onChange={exporter.setFormat} />
        {view.format === "encrypted" && <>
            <BackupField label={t("data.export.passphrase_prompt")} type="password" value={view.passphrase}
                onChange={e => exporter.setPassphrase(e.target.value)} placeholder="••••••••••••" autoComplete="new-password"
                disabled={busy} error={view.passphraseError ? t("data.export.passphrase_too_short") : ""} />
            <BackupField label={t("data.export.confirm_passphrase")} type="password" value={view.confirmation}
                onChange={e => exporter.setConfirmation(e.target.value)} placeholder="••••••••••••" autoComplete="new-password"
                disabled={busy} error={view.confirmationError ? t("data.export.passphrase_mismatch") : ""} />
        </>}
        <BackupField label={t("data.backup.file")} value={view.filePath} readOnly title={view.filePath}
            browse={t("browse_file")} onBrowse={handleBrowse} disabled={busy} />
        {view.failure && <p className="data-error" role="alert">{t(view.failure)}</p>}
    </BackupDialog>;
};

const ImportModal = ({ t, onClose, onComplete }: ImportModalProps) => {
    const [restore] = useState(createBackupRestore);
    const view = useSyncExternalStore(restore.subscribe, restore.getSnapshot);
    useEffect(() => {
        const unsubscribe = subscribePrivacyInvalidation(scope => {
            if (scope === "all") restore.retire();
            else restore.hidePreview();
        });
        return () => {
            unsubscribe();
            restore.retire();
        };
    }, [restore]);

    const handleBrowse = () => {
        const access = beginPrivacyAccess("list");
        const stamp = getMainPageStamp();
        const authority = access && stamp && stamp.epoch === access.epoch ? {
            expectedHostInstanceId: stamp.instanceId,
            expectedEpoch: access.epoch,
            isCurrent: () => access.isCurrent() && getMainPageStamp()?.instanceId === stamp.instanceId,
        } : null;
        return restore.browse(authority, () => open({
            title: t("data.import.title"), multiple: false,
            filters: [{ name: "Backup", extensions: ["json", "dzc", "tiez"] }],
        }), async source => {
            const access = beginPrivacyAccess();
            return {
                result: await invoke<BackupInspection>("inspect_backup_file", source),
                canReveal: () => access?.isCurrent() ?? false,
            };
        });
    };

    const handleImport = async () => {
        const receipt = await restore.submit(request => invoke<BackupImportReceipt>("import_from_file", request));
        if (receipt) {
            onComplete(receipt);
            onClose();
        }
    };

    const busy = view.status !== "idle";
    const close = () => { if (!busy) onClose(); };
    return <BackupDialog title={t("data.import.title")} busy={busy} onClose={close}
        actions={{ cancelLabel: t("cancel"), confirmLabel: t(busy ? "processing" : "data.import.title"),
            confirmDisabled: !restore.canSubmit(), onCancel: close, onConfirm: handleImport }}>
        <BackupChoices label={t("data.import.mode")} value={view.mode}
            options={[{ value: "merge", label: t("data.import.merge") }, { value: "replace", label: t("data.import.replace") }]}
            disabled={busy} onChange={restore.setMode} />
        {view.mode === "replace" && <BackupReplaceConfirmation label={t("native_backup_replace_confirm")}
            checked={view.replaceConfirmed} disabled={busy || !view.sourceBound} onChange={restore.setConfirmed} />}
        {view.mode === "replace" && view.format && !view.sourceBound &&
            <p className="data-error" role="status">{t("native_backup_source_unverified")}</p>}
        <BackupField label={t("data.backup.file")} value={view.filePath} readOnly title={view.filePath}
            browse={t("browse_file")} onBrowse={handleBrowse} disabled={busy} />
        {view.format === "encrypted" && <BackupField label={t("data.import.passphrase_prompt")} type="password"
            value={view.passphrase} onChange={e => restore.setPassphrase(e.target.value)} placeholder="••••••••••••"
            autoComplete="off" disabled={busy} error={view.passphraseError ? t("native_backup_password_required") : ""} />}
        {view.previewEntries.length > 0 &&
            <BackupPreview label={t("data.import.preview")} entries={view.previewEntries} />}
        {view.failure && <p className="data-error" role="alert">{t(view.failure)}</p>}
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
    useEffect(() => {
        if (backupDialog) requestMainEditorFocus();
    }, [backupDialog]);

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

    const currentPath = displayPath(receipt?.path ?? dataPath);

    return (
        <>
            <SettingsSectionCard title={t("data_management")} collapsed={collapsed} onToggle={onToggle}>
                <div className="setting-item column no-border">
                    <div className="data-path-header">
                        <span className="item-label data-path-label">{t("data_path")}</span>
                        <div className="data-path-actions">
                            {receipt ? (
                                <DataAction disabled={busy} onClick={profile.retryRestart}>{t("common_retry")}</DataAction>
                            ) : <>
                                <DataAction disabled={!dataPath || backupDisabled || backupDialog !== null}
                                    onClick={changeDirectory}>{t("change_app")}</DataAction>
                                <DataAction disabled={!dataPath || checking || busy}
                                    onClick={profile.openFolder}>{t("open_folder")}</DataAction>
                            </>}
                        </div>
                    </div>
                    <div className="data-panel" title={currentPath}>{currentPath}</div>
                </div>
                {busy && <p className="settings-value" role="status">{t("processing")}</p>}
                {receipt && !busy && !profileError &&
                    <p className="settings-value" role="status">{t("data_move_retry")}</p>}
                {profileError && <p className="data-error" role="alert">{profileError}</p>}

                <div className="data-actions-row">
                    <DataAction icon="export" disabled={backupDisabled} onClick={() => openBackup("export")}>
                        {t("data.export.title")}
                    </DataAction>
                    <DataAction icon="import" disabled={backupDisabled} onClick={() => openBackup("import")}>
                        {t("data.import.title")}
                    </DataAction>
                </div>
                {privateSession && <p className="settings-value">{t("native_backup_private")}</p>}
                {completionText && <p className="settings-value" role="status">{completionText}</p>}
            </SettingsSectionCard>

            {backupDialog === "export" && (
                <ExportModal t={t} onClose={() => setBackupDialog(null)} onComplete={() => setCompleted("export")} />
            )}
            {backupDialog === "import" && (
                <ImportModal t={t} onClose={() => setBackupDialog(null)} onComplete={setCompleted} />
            )}
        </>
    );
};

export default DataSettingsGroup;

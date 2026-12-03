import { getVersion } from "@tauri-apps/api/app";
import { Channel } from "@tauri-apps/api/core";
import { listen } from "@tauri-apps/api/event";
import { openUrl } from "@tauri-apps/plugin-opener";
import { invoke } from "../../../shared/lib/desktopInvoke";
import { desktopSettings, captureSettingsAccess } from "../../../shared/desktop/settings";
import { updateAutoCheckSetting, updateChannelSetting } from "../../../shared/protocol/settings";
import { createUpdater, type CompletedCheck, type UpdateProgress } from "../controller/updater";

export const updater = createUpdater({
    version: getVersion,
    support: () => invoke("get_update_support"),
    completed: channel => invoke("get_completed_update_check", { channel }),
    async observeCompleted(accept) {
        await listen<CompletedCheck>("update-check-completed", event => accept(event.payload));
    },
    save: ({ key, value }) => desktopSettings.save({
        key: key === "autoCheck" ? updateAutoCheckSetting.key : updateChannelSetting.key,
        value: String(value),
    }, captureSettingsAccess()),
    check: channel => invoke("check_for_update", { channel }),
    install(updateId, accept) {
        const onProgress = new Channel<UpdateProgress>(accept);
        return invoke("install_update", { updateId, onProgress });
    },
    open: openUrl,
});

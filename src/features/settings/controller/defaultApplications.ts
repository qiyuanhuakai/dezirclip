import type { DefaultAppsMap, InstalledAppOption } from "../../app/types";

const SYSTEM_DEFAULT = "__system_default__";
const contentTypes = ["text", "rich_text", "image", "video", "code", "url"] as const;
type ContentType = typeof contentTypes[number];

const systemOptionValue = (type: ContentType) => `${SYSTEM_DEFAULT}::${type}`;
const appName = (path: string) => (path.split(/[/\\]/).pop() || path).replace(/\.exe$/i, "");

export function defaultApplicationChoices(installedApps: readonly InstalledAppOption[],
    defaults: DefaultAppsMap, settings: Record<string, string>, t: (key: string) => string,
) {
    const installedByPath = new Map<string, string>();
    const nameCounts = new Map<string, number>();
    for (const { value, label } of installedApps) {
        if (!value || installedByPath.has(value)) continue;
        const name = label || appName(value);
        installedByPath.set(value, name);
        const folded = name.toLowerCase();
        nameCounts.set(folded, (nameCounts.get(folded) ?? 0) + 1);
    }
    const appOptions = Array.from(installedByPath, ([value, label]) => ({
        value,
        label: (nameCounts.get(label.toLowerCase()) ?? 0) > 1 ? `${label} (${value})` : label,
    }));
    return contentTypes.map(type => {
        const systemDefault = defaults[type];
        const inherited = type === "code" ? settings["app.text"] : "";
        const name = inherited ? installedByPath.get(inherited) || appName(inherited) : appName(systemDefault ?? "");
        const fallbackLabel = t(inherited ? "default_app_follow_text" : "system_default");
        const systemValue = systemOptionValue(type);
        const saved = settings[`app.${type}`];
        const options = [{ value: systemValue, label: name ? `${fallbackLabel} (${name})` : fallbackLabel }, ...appOptions];
        if (saved && !installedByPath.has(saved)) options.push({ value: saved, label: appName(saved) });
        return {
            type, systemDefault, options,
            value: saved || systemValue,
            savedLabel: saved ? appName(saved) : "",
        };
    });
}

export function createDefaultApplications() {
    let pending: object | undefined;
    const listeners = new Set<() => void>();
    const publish = (value: object | undefined) => {
        pending = value;
        listeners.forEach(listener => listener());
    };

    return {
        getSnapshot: () => pending !== undefined,
        subscribe(listener: () => void) {
            listeners.add(listener);
            return () => { listeners.delete(listener); };
        },
        async save(type: ContentType, selected: string, ports: {
            isCurrent(): boolean; write(type: ContentType, value: string): void | Promise<boolean | void>;
        }) {
            if (pending || !ports.isCurrent()) return;
            const request = {};
            publish(request);
            try {
                if (pending === request && ports.isCurrent()) {
                    await ports.write(type, selected === systemOptionValue(type) ? "" : selected);
                }
            } finally {
                if (pending === request) publish(undefined);
            }
        },
        retire() {
            if (pending) publish(undefined);
        },
    };
}

import { useEffect, useState } from "react";
import { Slider } from "@deziro/ui-react/controls";
import { invoke } from "../../../shared/lib/desktopInvoke";
import SettingsSelect from "./SettingsSelect";
import { SettingsField } from "./SettingsFields";

type Props = { t: (key: string) => string; value: string; busy: boolean; save: (value: string) => void };

export default function PasteSettings({ t, value, busy, save }: Props) {
    const [caps, setCaps] = useState<string[]>([]);
    useEffect(() => {
        let live = true;
        void invoke<{paste_options?: string[]}>("get_platform_info")
            .then(info => { if (live) setCaps(info?.paste_options ?? []); }).catch(() => {});
        return () => { live = false; };
    }, []);
    const [raw, ...rules] = value.split(";");
    const method = raw === "game_mode" ? "keyboard:10" : raw || "auto";
    const custom = method.startsWith("custom:");
    const typing = method.startsWith("keyboard:");
    const strategy = method === "auto" || method === "special" ? method :
        typing || method === "text_insert" || method === "direct" ? "text_insert" : "shortcut";
    const set = (next: string) => save([next, ...rules].join(";"));
    const [delay, setDelay] = useState(10);
    useEffect(() => { if (typing) setDelay(Number(method.slice(9))); }, [method, typing]);
    const option = (id: string, key: string) => ({id, label: t(key)});
    const has = (key: string) => caps.includes(key);
    const choices = [option("auto","paste_auto")];
    if (has("shortcut")) choices.push(option("shortcut","paste_shortcut"));
    if (has("keyboard") || has("direct")) choices.push(option("text_insert","paste_text"));
    if (has("special")) choices.push(option("special","paste_special"));
    const select = (label: string, options: {id:string;label:string}[], current: string) => (
        <SettingsField>
            <span className="item-label" title={t("paste_method_hint")}>{t(label)}</span>
            <SettingsSelect label={t(label)} options={options} value={current}
                width="max(160px, 13em)" onChange={next => { if (!busy) set(next === "custom" ? "custom:Ctrl+Shift+V" : next); }} />
        </SettingsField>
    );
    const input = (label: string, initial: string, hint: string, accept: (text:string) => void) => (
        <SettingsField>
            <span className="item-label" title={t(hint)}>{t(label)}</span>
            <input className="deziro-text-field" aria-label={t(label)} key={initial} disabled={busy}
                defaultValue={initial} placeholder={label === "paste_app" ? "app.exe" : "Ctrl+Shift+V"}
                onKeyDown={event => {
                    if (event.key !== "Enter" || event.nativeEvent.isComposing) return;
                    event.preventDefault();
                    const text = event.currentTarget.value.trim();
                    if (text && !/[;=]/.test(text)) accept(text);
                }} />
        </SettingsField>
    );
    return <>
        {select("paste_method", choices, strategy)}
        {!choices.some(choice => choice.id === strategy) && <p className="settings-description">{t("paste_unavailable")}</p>}
        {strategy === "shortcut" && has("shortcut") && <>
            {select("paste_keys", [option("shortcut","paste_default"), option("ctrl_v","paste_method_ctrl_v"),
                option("shift_insert","paste_method_shift_insert"), {id:"ctrl_shift_v",label:"Ctrl+Shift+V"},
                option("custom","paste_custom")], custom ? "custom" : method)}
            {custom && input("paste_custom_keys", method.slice(7), "paste_custom_hint", chord => set("custom:" + chord))}
        </>}
        {strategy === "text_insert" && <>
            {select("paste_input", [option("text_insert","paste_choose"),
                ...(has("keyboard") ? [option("keyboard:10","paste_keyboard")] : []),
                ...(has("direct") ? [option("direct","paste_direct")] : [])], typing ? "keyboard:10" : method)}
            {typing && has("keyboard") && <SettingsField>
                <span className="item-label">{t("paste_interval")} · {delay} ms</span>
                <Slider min={1} max={100} step="1" value={delay} aria-label={t("paste_interval")}
                    onChange={event => setDelay(Number(event.target.value))}
                    onPointerUp={() => set("keyboard:" + delay)} onKeyUp={() => set("keyboard:" + delay)} />
            </SettingsField>}
        </>}
        {input("paste_app", "", "paste_app_hint", app => save([method, ...rules.filter(rule =>
            rule.split("=")[0].toLowerCase() !== app.toLowerCase()), app + "=" + method].join(";")))}
        {rules.map(rule => <SettingsField key={rule}>
            <span className="item-label">{rule.split("=")[0]}</span>
            <button className="action-btn" disabled={busy} onClick={() => save([method, ...rules.filter(r => r !== rule)].join(";"))}>{t("paste_remove")}</button>
        </SettingsField>)}
    </>;
}

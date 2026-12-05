import { SettingsToggle } from "@deziro/ui-react/components/SettingsToggle";
import { TextArea } from "@deziro/ui-react/components/TextField";
import { useId, type ComponentType } from "react";
import { ChevronDown, ChevronRight } from "lucide-react";
import { invoke } from "../../../../shared/lib/desktopInvoke";
import { usePrivacyTextDrafts } from "../../hooks/usePrivacyTextDrafts";
import { sourceExclusionsKey, customPatternsKey } from "../../controller/privacyTextDrafts";
import { PrivacySessionSection } from "./PrivacySessionSection";
import PrivacyRulesManager from "./PrivacyRulesManager";
import type { LabelWithHintProps } from "../SettingsPanel.types";

interface PrivacySettingsGroupProps {
    t: (key: string) => string;
    collapsed: boolean;
    visible?: boolean;
    onToggle: () => void;
    LabelWithHint: ComponentType<LabelWithHintProps>;
    appSettings: Record<string, string>;
    privacyProtection: boolean;
    setPrivacyProtection: (val: boolean) => void;
    privacyProtectionKinds: string[];
    setPrivacyProtectionKinds: (val: string[]) => void;
    privacyKindsOpen: boolean;
    setPrivacyKindsOpen: (val: boolean) => void;
    privacyRulesOpen: boolean;
    setPrivacyRulesOpen: (val: boolean) => void;
}

export default function PrivacySettingsGroup(props: PrivacySettingsGroupProps) {
    const detectionId = useId();
    const drafts = usePrivacyTextDrafts(props.appSettings, props.visible !== false && !props.collapsed, props.privacyRulesOpen);
    const exclusions = drafts.view(sourceExclusionsKey);
    const rules = drafts.view(customPatternsKey);
    return <div className={`settings-group ${props.collapsed ? "collapsed" : ""}`}>
        <div className="group-header" onClick={props.onToggle}>
            <h3>{props.t("privacy_settings")}</h3>
            {props.collapsed ? <ChevronRight size={16} /> : <ChevronDown size={16} />}
        </div>
        {!props.collapsed && <div className="group-content">
                    <PrivacySessionSection t={props.t} appSettings={props.appSettings} />
                    <PrivacyRulesManager t={props.t} />
                    <div className="setting-item">
                        <props.LabelWithHint
                            label={props.t('privacy_protection')}
                            hintKey="privacy_protection"
                        />
                        <SettingsToggle aria-label={props.t('privacy_protection')} checked={props.privacyProtection}
                                onChange={(e) => {
                                    const val = e.target.checked;
                                    props.setPrivacyProtection(val);
                                    invoke('set_privacy_protection', { enabled: val }).catch(console.error);
                                }} />
                    </div>

                    <div className="setting-item column source-exclusion-setting">
                        <props.LabelWithHint
                            label={props.t('excluded_source_apps')}
                            hintKey="excluded_source_apps"
                            hint={<>{props.t("excluded_source_apps_hint")}<br />{props.t("privacy_rules_legacy_exclusions_hint")}</>}
                        />
                        <TextArea className="search-input source-exclusion-input"
                            aria-label={props.t('excluded_source_apps')}
                            placeholder={props.t('excluded_source_apps_placeholder')}
                            value={exclusions.value} readOnly={drafts.disabled}
                            onFocus={() => invoke('focus_clipboard_window').catch(console.error)}
                            onCompositionStart={() => drafts.startComposition(sourceExclusionsKey)}
                            onCompositionEnd={event => drafts.edit(sourceExclusionsKey, event.currentTarget.value, true)}
                            onChange={event => drafts.edit(sourceExclusionsKey, event.currentTarget.value)}
                            onBlur={() => drafts.finish(sourceExclusionsKey)}
                            spellCheck={false}
                        />
                        {exclusions.failed && (
                            <p role="alert">{props.t("privacy_rules_save_failed")}{" "}
                                <button type="button" className="btn-icon settings-action" disabled={drafts.disabled}
                                    onClick={() => drafts.retry(sourceExclusionsKey)}>
                                    {props.t("common_retry")}
                                </button>
                            </p>
                        )}
                    </div>

                    <div className="setting-item column">
                        <div style={{ display: 'flex', alignItems: 'center', gap: '6px' }}>
                            <button
                                type="button"
                                className="btn-icon"
                                onClick={() => props.setPrivacyKindsOpen(!props.privacyKindsOpen)}
                                aria-label={props.t('privacy_protection_kinds')}
                                aria-expanded={props.privacyKindsOpen}
                                style={{ width: '24px', height: '24px' }}
                            >
                                {props.privacyKindsOpen ? <ChevronDown size={12} /> : <ChevronRight size={12} />}
                            </button>
                            <span className="item-label" style={{ fontWeight: 400 }}>{props.t('privacy_protection_kinds')}</span>
                        </div>
                        {props.privacyKindsOpen && (
                            <div className="privacy-detection-options" role="group" aria-label={props.t("privacy_protection_kinds")}>
                                {[
                                    { value: 'phone', label: props.t('privacy_kind_phone') },
                                    { value: 'idcard', label: props.t('privacy_kind_idcard') },
                                    { value: 'email', label: props.t('privacy_kind_email') },
                                    { value: 'secret', label: props.t('privacy_kind_secret') },
                                    { value: 'password', label: props.t('privacy_kind_password') || "Strong Password" },
                                ].map(option => {
                                    const id = `${detectionId}-${option.value}`;
                                    return <div className="privacy-kind-option" key={option.value}>
                                        <SettingsToggle id={id} aria-label={option.label}
                                            checked={props.privacyProtectionKinds.includes(option.value)}
                                            onChange={event => {
                                                const next = event.currentTarget.checked
                                                    ? [...props.privacyProtectionKinds, option.value]
                                                    : props.privacyProtectionKinds.filter(kind => kind !== option.value);
                                                props.setPrivacyProtectionKinds(next);
                                                invoke('set_privacy_protection_kinds', { kinds: next }).catch(console.error);
                                            }} />
                                        <label htmlFor={id} className="privacy-kind-label">{option.label}</label>
                                    </div>;
                                })}
                            </div>
                        )}
                    </div>

                    <div className="setting-item column">
                        <div style={{ display: 'flex', alignItems: 'center', gap: '6px' }}>
                            <button
                                type="button"
                                className="btn-icon"
                                onClick={() => props.setPrivacyRulesOpen(!props.privacyRulesOpen)}
                                aria-label={props.t('privacy_protection_custom_rules')}
                                aria-expanded={props.privacyRulesOpen}
                                style={{ width: '24px', height: '24px' }}
                            >
                                {props.privacyRulesOpen ? <ChevronDown size={12} /> : <ChevronRight size={12} />}
                            </button>
                            <props.LabelWithHint
                                label={props.t('privacy_protection_custom_rules')}
                                hintKey="privacy_protection_custom_rules"
                                labelStyle={{ fontWeight: 400 }}
                            />
                        </div>
                        {props.privacyRulesOpen && (
                            <div className="privacy-patterns-field"><TextArea className="search-input privacy-patterns-input"
                                aria-label={props.t("privacy_protection_custom_rules")}
                                placeholder={props.t('privacy_protection_custom_rules_placeholder')}
                                value={rules.value} readOnly={drafts.disabled}
                                onFocus={() => {
                                    if (import.meta.env.MODE !== "mygo") void invoke("focus_clipboard_window").catch(console.error);
                                }}
                                onCompositionStart={() => drafts.startComposition(customPatternsKey)}
                                onCompositionEnd={event => drafts.edit(customPatternsKey, event.currentTarget.value, true)}
                                onBlur={() => drafts.finish(customPatternsKey)}
                                onChange={event => drafts.edit(customPatternsKey, event.currentTarget.value)}
                            /></div>
                        )}
                        {rules.failed && (
                            <p role="alert">{props.t("privacy_rules_save_failed")}{" "}
                                <button type="button" className="btn-icon settings-action" disabled={drafts.disabled}
                                    onClick={() => drafts.retry(customPatternsKey)}>
                                    {props.t("common_retry")}
                                </button>
                            </p>
                        )}
                    </div>

        </div>}
    </div>;
}

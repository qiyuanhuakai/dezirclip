import { useEffect, useState, useSyncExternalStore } from "react";
import { PrivacyRuleCard, PrivacyRuleGrid, PrivacyRulesHeading } from "@deziro/ui-react/components/PrivacySettings";
import { invoke } from "../../../../shared/lib/desktopInvoke";
import { usePrivacySession } from "../../../../shared/hooks/usePrivacySession";
import { beginPrivacyAccess, getMainPageStamp, refreshPrivacyState } from "../../../../shared/lib/privacySession";
import { createPrivacyRules, type PrivacyRule, type RuleAccess } from "../../controller/privacyRules";
import "@deziro/ui-react/styles/components/privacy.css";

function captureRuleAccess(): RuleAccess | null {
  const access = beginPrivacyAccess();
  const stamp = getMainPageStamp();
  if (!access || !stamp || access.epoch !== stamp.epoch) return null;
  return {
    epoch: access.epoch, hostInstanceId: stamp.instanceId,
    isCurrent: () => access.isCurrent() && getMainPageStamp()?.instanceId === stamp.instanceId,
  };
}

const boundArgs = (access: RuleAccess) => ({ expectedEpoch: access.epoch, expectedHostInstanceId: access.hostInstanceId });
const ruleLabels = {
  exact_exception: "privacy_rule_exact_exception",
  ignore_source: "privacy_rule_ignore_source",
  protect_source: "privacy_rule_protect_source",
};
const ruleScopes = {
  exact_exception: "privacy_rule_scope_exact_exception",
  ignore_source: "privacy_rule_scope_ignore_source",
  protect_source: "privacy_rule_scope_protect_source",
};

export default function PrivacyRulesManager({ t }: { t: (key: string) => string }) {
  const state = usePrivacySession();
  const [controller] = useState(() => createPrivacyRules({
    list: access => invoke<PrivacyRule[]>("get_privacy_rules", boundArgs(access)),
    remove: (ruleId, access) => invoke("remove_privacy_rule", { ruleId, ...boundArgs(access) }),
    refresh: refreshPrivacyState,
  }));
  const { access, rules, phase, confirmation, busy, error } = useSyncExternalStore(controller.subscribe, controller.getSnapshot);
  const ready = state.phase === "ready" && access?.isCurrent();
  const disabled = !ready || state.pending || busy;

  useEffect(() => {
    void controller.load(captureRuleAccess());
    return () => { void controller.load(null); };
  }, [controller, state.generation, state.phase]);

  return <section id="privacy-rule-manager" className="privacy-rule-manager" tabIndex={-1} aria-labelledby="privacy-rules-heading">
    <PrivacyRulesHeading label={t("privacy_rules_title")} count={ready && phase === "ready" ? rules.length : undefined} id="privacy-rules-heading" />
    {!ready ? <p role="status" className="settings-description">{t("privacy_state_unavailable")}</p>
      : phase === "loading" ? <p role="status" className="settings-description">{t("privacy_rules_loading")}</p>
      : phase === "failed" ? <p role="alert" className="privacy-action-error">{t("privacy_rules_load_failed")}</p>
      : rules.length === 0 ? <p className="settings-description">{t("privacy_rules_empty")}</p>
      : <PrivacyRuleGrid>{rules.map(rule => {
        const source = rule.source_app || t("privacy_source_unknown");
        const exact = rule.kind === "exact_exception";
        const created = new Date(rule.created_at_ms);
        const validDate = Number.isFinite(created.getTime());
        return <PrivacyRuleCard key={rule.id} title={t(ruleLabels[rule.kind])} source={source} scope={t(ruleScopes[rule.kind])}
          identifier={<span title={rule.id}>{t("privacy_rule_identifier")} {rule.id.slice(0, 8)}</span>}
          created={<span>{t("privacy_rule_created")} <time dateTime={validDate ? created.toISOString() : undefined}>{validDate ? created.toLocaleString() : "\u2014"}</time></span>}
          removeLabel={t(exact ? "privacy_rule_revoke_exception" : "privacy_rule_remove")} disabled={disabled}
          onRequestRemove={() => { if (!disabled) controller.confirm(rule.id); }}
          confirming={confirmation === rule.id ? {
            label: t("privacy_rule_delete_title"),
            prompt: t(exact ? "privacy_rule_delete_exact_confirm" : "privacy_rule_delete_source_confirm").replace("{source}", source),
            cancelLabel: t("cancel"), onCancel: () => controller.confirm(null),
            onConfirm: () => { if (!disabled) void controller.remove(rule.id); },
          } : undefined} />;
      })}</PrivacyRuleGrid>}
    {ready && error && <p role="alert" className="privacy-action-error">{t("privacy_rules_action_failed")}</p>}
    {(phase === "failed" || error || !ready) && <button type="button" className="btn-icon settings-action" disabled={busy || state.phase === "loading"}
      onClick={() => { void controller.retry(); }}>{t("privacy_retry")}</button>}
  </section>;
}

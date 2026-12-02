export const sourceExclusionsKey = "app.excluded_source_apps";
export const customPatternsKey = "app.privacy_protection_custom_rules";
const keys = [sourceExclusionsKey, customPatternsKey] as const;
export type PrivacyTextKey = typeof keys[number];

export interface PrivacyTextScope {
  readonly instance: string;
  readonly private: boolean;
}

export interface PrivacyTextWrite extends PrivacyTextScope {
  readonly key: PrivacyTextKey;
  readonly value: string;
  readonly expectedValue: string;
}

interface Draft {
  observed: string;
  saved: string;
  expected: string;
  text: string | null;
  composition: string | null;
  scope: PrivacyTextScope | null;
  running: boolean;
  requested: boolean;
  failed: boolean;
  timer: ReturnType<typeof setTimeout> | null;
}

function emptyDraft(value: string): Draft {
  return {
    observed: value, saved: value, expected: value, text: null, composition: null,
    scope: null, running: false, requested: false, failed: false, timer: null,
  };
}

export function createPrivacyTextDrafts(save: (write: PrivacyTextWrite) => Promise<void>) {
  const fields = { [sourceExclusionsKey]: emptyDraft(""), [customPatternsKey]: emptyDraft("") };
  let owner: string | null = null;
  let revision = 0;
  let tail = Promise.resolve();
  const listeners = new Set<() => void>();

  function changed() {
    revision++;
    listeners.forEach(listener => listener());
  }

  function clearTimer(field: Draft) {
    if (field.timer !== null) clearTimeout(field.timer);
    field.timer = null;
  }

  function flush(key: PrivacyTextKey) {
    const field = fields[key];
    if (field.failed || field.text === null || !field.scope) return;
    if (field.running) {
      field.requested = true;
      return;
    }
    field.running = true;
    field.requested = false;
    const request: PrivacyTextWrite = { ...field.scope, key, value: field.text, expectedValue: field.expected };
    const current = () => owner === request.instance && fields[key] === field;
    tail = tail.then(async () => {
      if (!current()) return;
      try {
        await save(request);
        if (!current()) return;
        field.saved = request.value;
        field.expected = request.value;
        if (field.text === request.value) field.text = null;
      } catch {
        if (current()) field.failed = true;
      } finally {
        if (current()) {
          field.running = false;
          changed();
          if (field.requested && field.timer === null) flush(key);
        }
      }
    });
  }

  function finish(key: PrivacyTextKey) {
    const field = fields[key];
    clearTimer(field);
    field.composition = null;
    flush(key);
    changed();
  }

  return {
    subscribe(listener: () => void) {
      listeners.add(listener);
      return () => { listeners.delete(listener); };
    },
    getSnapshot: () => revision,
    sync(instance: string | null, saved: Record<string, string>) {
      const replaced = owner !== instance;
      if (replaced) owner = instance;
      let updated = replaced;
      for (const key of keys) {
        const value = instance ? saved[key] ?? "" : "";
        const field = fields[key];
        if (replaced) {
          clearTimer(field);
          fields[key] = emptyDraft(value);
        } else if (field.observed !== value) {
          field.observed = field.saved = value;
          updated = true;
        }
      }
      if (updated) changed();
    },
    view(key: PrivacyTextKey) {
      const field = fields[key];
      return { value: field.composition ?? field.text ?? field.saved, failed: field.failed };
    },
    startComposition(key: PrivacyTextKey) {
      const field = fields[key];
      clearTimer(field);
      field.composition = field.text ?? field.saved;
    },
    edit(key: PrivacyTextKey, value: string, scope: PrivacyTextScope, compositionEnded = false) {
      if (scope.instance !== owner) return;
      const field = fields[key];
      if (compositionEnded) field.composition = null;
      if (field.composition !== null) {
        field.composition = value;
      } else {
        if (field.text === null) {
          field.expected = field.saved;
          field.scope = scope;
        }
        field.text = !field.running && value === field.expected ? null : value;
        field.failed = false;
        if (key === customPatternsKey) {
          clearTimer(field);
          if (field.text !== null) {
            field.timer = setTimeout(() => {
              field.timer = null;
              flush(key);
            }, 250);
          }
        }
      }
      changed();
    },
    finish,
    finishAll() {
      for (const key of keys) finish(key);
    },
    retry(key: PrivacyTextKey, scope: PrivacyTextScope) {
      if (scope.instance !== owner) return;
      const field = fields[key];
      field.expected = field.saved;
      field.scope = scope;
      field.failed = false;
      finish(key);
    },
  };
}

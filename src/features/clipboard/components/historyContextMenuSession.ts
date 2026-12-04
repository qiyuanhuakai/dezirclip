let active: { dismiss: () => void } | null = null;
const listeners = new Set<() => void>();

export function historyContextMenuOpen(): boolean {
  return active !== null;
}

export function subscribeHistoryContextMenu(listener: () => void): () => void {
  listeners.add(listener);
  return () => { listeners.delete(listener); };
}

export function claimHistoryContextMenu(dismiss: () => void): () => void {
  const current = { dismiss };
  const previous = active;
  active = current;
  if (previous) previous.dismiss();
  else listeners.forEach(listener => listener());
  return () => {
    if (active !== current) return;
    active = null;
    listeners.forEach(listener => listener());
  };
}

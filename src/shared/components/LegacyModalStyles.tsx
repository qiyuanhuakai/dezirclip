import { lazy, Suspense, type ReactNode } from "react";
import { createDeferredStyles } from "../hooks/useDeferredStyles";

const legacyModalStyles = createDeferredStyles(() => import("../../styles/legacy-modal.css"), "modal");
const Styles = lazy(async () => {
  await legacyModalStyles.load();
  return { default: () => null };
});

export function LegacyModalStyles({ children }: { children: ReactNode }) {
  return <Suspense fallback={null}>
    <Styles />
    {children}
  </Suspense>;
}

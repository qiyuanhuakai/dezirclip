import { useBackendAppearance } from "../../../shared/hooks/useBackendAppearance";
import QuickPasteWindow from "./QuickPasteWindow";
import "@deziro/ui-react/styles/components/privacy.css";

export default function LegacyQuickPasteWindow() {
  const setRingLayout = useBackendAppearance();
  return <QuickPasteWindow setRingLayout={setRingLayout} />;
}

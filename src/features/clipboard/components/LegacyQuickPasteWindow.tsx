import { useBackendAppearance } from "../../../shared/hooks/useBackendAppearance";
import QuickPasteWindow from "./QuickPasteWindow";
import "../../settings/styles/privacy.css";

export default function LegacyQuickPasteWindow() {
  const setRingLayout = useBackendAppearance();
  return <QuickPasteWindow setRingLayout={setRingLayout} />;
}

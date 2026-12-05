import { useBackendAppearance } from "../../../shared/hooks/useBackendAppearance";
import CompactPreviewWindow from "./CompactPreviewWindow";

export default function LegacyCompactPreviewWindow() {
    useBackendAppearance();
    return <CompactPreviewWindow />;
}

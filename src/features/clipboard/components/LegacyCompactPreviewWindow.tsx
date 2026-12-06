import { useBackendAppearance } from "../../../shared/hooks/useBackendAppearance";
import CompactPreviewWindow from "./CompactPreviewWindow";
import "@deziro/ui-react/styles/components/compact-preview.css";

export default function LegacyCompactPreviewWindow() {
    useBackendAppearance();
    return <CompactPreviewWindow />;
}

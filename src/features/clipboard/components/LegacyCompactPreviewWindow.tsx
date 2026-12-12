import { useBackendAppearance } from "../../../shared/hooks/useBackendAppearance";
import CompactPreviewWindow from "./CompactPreviewWindow";
import "@deziro/ui-react/styles/components/compact-popover.css";
import "@deziro/ui-react/styles/components/compact-preview.css";
import "@deziro/ui-react/styles/components/rich-text-content.css";
import "@deziro/ui-react/styles/components/utilities.css";
import "../../../styles/compact-preview-compat.css";

export default function LegacyCompactPreviewWindow() {
    useBackendAppearance();
    return <CompactPreviewWindow />;
}

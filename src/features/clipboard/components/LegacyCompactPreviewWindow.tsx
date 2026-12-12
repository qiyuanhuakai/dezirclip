import { useBackendAppearance } from "../../../shared/hooks/useBackendAppearance";
import CompactPreviewWindow from "./CompactPreviewWindow";
import "../../../styles/legacy/compact-popover.css";
import "../styles/compact-preview.css";
import "../styles/rich-text-content.css";
import "../../../styles/legacy/popover-overrides.css";
import "../../../styles/compact-preview-compat.css";

export default function LegacyCompactPreviewWindow() {
    useBackendAppearance();
    return <CompactPreviewWindow />;
}

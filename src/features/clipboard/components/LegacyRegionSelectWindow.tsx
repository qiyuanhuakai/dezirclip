import { useLayoutEffect } from "react";
import { useBackendAppearance } from "../../../shared/hooks/useBackendAppearance";
import RegionSelectWindow from "./RegionSelectWindow";

export default function LegacyRegionSelectWindow() {
  useBackendAppearance();
  useLayoutEffect(() => {
    document.body.classList.add("region-select");
    return () => { document.body.classList.remove("region-select"); };
  }, []);
  return <RegionSelectWindow />;
}

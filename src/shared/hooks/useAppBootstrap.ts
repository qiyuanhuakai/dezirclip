import { useEffect, type Dispatch, type SetStateAction } from "react";
import { invoke } from "../lib/desktopInvoke";
import { desktopProfile } from "../desktop/profile";

interface UseAppBootstrapOptions {
  setDataPath: Dispatch<SetStateAction<string>>;
  setAutoStart: Dispatch<SetStateAction<boolean>>;
}

export const useAppBootstrap = ({ setDataPath, setAutoStart }: UseAppBootstrapOptions) => {
  useEffect(() => {
    desktopProfile.dataPath().then(setDataPath).catch(console.error);
    invoke<boolean>("is_autostart_enabled").then(setAutoStart).catch(console.error);
  }, [setAutoStart, setDataPath]);
};

import { useEffect, useRef, type ReactNode } from "react";

export function WheelHotZone({ onWheel, children }: {
    readonly onWheel: (event: WheelEvent) => void;
    readonly children: ReactNode;
}) {
    const ref = useRef<HTMLDivElement>(null);
    useEffect(() => {
        const element = ref.current;
        if (!element) return;
        element.addEventListener("wheel", onWheel, { passive: true });
        return () => element.removeEventListener("wheel", onWheel);
    }, [onWheel]);

    return <div ref={ref} style={{ flex: 1, overflow: "hidden", display: "flex", flexDirection: "column", minHeight: 0 }}>
        {children}
    </div>;
}

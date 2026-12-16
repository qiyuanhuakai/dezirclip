import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { render, fireEvent, screen, waitFor } from "@testing-library/react";
import QrCodeDialog from "./QrCodeDialog";
import type { QrTarget } from "../controller/qrPreview";

vi.mock("@tauri-apps/api/core", () => ({
  invoke: vi.fn(),
}));
vi.mock("../../../shared/lib/privacySession", () => ({
  beginPrivacyAccess: () => ({ epoch: 0, isCurrent: () => true }),
  subscribePrivacyInvalidation: () => () => {},
  invokePrivacyBound: (command: string, args: Record<string, unknown>) => invoke(command, args),
}));

import { invoke } from "@tauri-apps/api/core";
const mockInvoke = vi.mocked(invoke);

const MOCK_DATA_URL = "data:image/png;base64,AAAA";
const DIGEST = "a".repeat(64);

function makeTarget(): QrTarget {
  return { id: 1, host: "test-host", protected: false, access: { epoch: 0, isCurrent: () => true } };
}

describe("QrCodeDialog", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mockInvoke.mockImplementation(async (cmd: string) => {
      if (cmd === "get_history_qr") {
        return { image: MOCK_DATA_URL, summary: "https://example.com", content_sha256: DIGEST };
      }
      return null;
    });
  });

  it("renders with entry content visible", async () => {
    const target = makeTarget();
    render(<QrCodeDialog target={target} onClose={vi.fn()} />);

    expect(screen.getByRole("dialog")).toBeInTheDocument();
    expect(screen.getByText("二维码")).toBeInTheDocument();
    await waitFor(() => {
      expect(screen.getByText("https://example.com")).toBeInTheDocument();
    });
  });

  it("fits a short link to whole physical pixels at 125% scaling", async () => {
    render(<QrCodeDialog target={makeTarget()} onClose={vi.fn()} />);
    const image = await screen.findByRole("img");
    Object.defineProperty(image, "naturalWidth", { value: 37 });
    const box = image.parentElement!;
    vi.spyOn(box, "getBoundingClientRect").mockReturnValue(new DOMRect(67.2, 76.4, 116, 116));
    vi.stubGlobal("devicePixelRatio", 1.25);
    try {
      fireEvent.load(image);
      expect(parseFloat(image.style.width) * 1.25).toBeCloseTo(111);
      expect(image.style.height).toBe(image.style.width);
      for (const edge of [67.2 + parseFloat(image.style.left), 76.4 + parseFloat(image.style.top)]) {
        expect(edge * 1.25).toBeCloseTo(Math.round(edge * 1.25));
      }
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it("restores a compact window when an enlarged QR preview is unmounted", async () => {
    const { unmount } = render(<QrCodeDialog target={makeTarget()} onClose={vi.fn()} />);
    const image = await screen.findByRole("img");
    Object.defineProperty(image, "naturalWidth", { value: 185 });
    vi.stubGlobal("innerWidth", 352);
    try {
      fireEvent.click(image);
      expect(mockInvoke).toHaveBeenCalledWith("set_history_qr_zoom", { modules: 185 });
      unmount();
      expect(mockInvoke).toHaveBeenCalledWith("set_history_qr_zoom", { modules: 0 });
      expect(mockInvoke.mock.calls.filter(([cmd]) => cmd === "get_history_qr")).toHaveLength(1);
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it("close button calls onClose", async () => {
    const onClose = vi.fn();
    const target = makeTarget();
    render(<QrCodeDialog target={target} onClose={onClose} />);

    const closeBtn = screen.getByText("关闭");
    fireEvent.click(closeBtn);

    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it("copy SVG button writes SVG to clipboard", async () => {
    const target = makeTarget();
    render(<QrCodeDialog target={target} onClose={vi.fn()} />);

    const copyBtn = screen.getByText("复制 SVG");
    await waitFor(() => expect(copyBtn).toBeEnabled());
    fireEvent.click(copyBtn);

    await waitFor(() => {
      expect(mockInvoke).toHaveBeenCalledWith("copy_history_qr", {
        itemId: 1, expectedHostInstanceId: "test-host", expectedPrivacyEpoch: 0,
        allowSensitive: false, contentSha256: DIGEST,
      });
    });
  });

  it("ESC key closes dialog", async () => {
    const onClose = vi.fn();
    const target = makeTarget();
    render(<QrCodeDialog target={target} onClose={onClose} />);

    fireEvent(screen.getByRole("dialog"), new Event("cancel", { cancelable: true }));

    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it("clicking overlay backdrop closes dialog", async () => {
    const onClose = vi.fn();
    const target = makeTarget();
    const { container } = render(
      <QrCodeDialog target={target} onClose={onClose} />
    );

    const overlay = container.querySelector(".qr-dialog-overlay");
    fireEvent.click(overlay!);

    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it("displays an error when the Host cannot generate the preview", async () => {
    const target = makeTarget();
    mockInvoke.mockImplementation(async command => {
      if (command === "get_history_qr") throw new Error("InvalidRequest");
      return null;
    });
    render(<QrCodeDialog target={target} onClose={vi.fn()} />);

    await waitFor(() => expect(screen.getByRole("alert")).toBeInTheDocument());
    expect(mockInvoke).toHaveBeenCalledWith("activate_window_focus");
    expect(screen.getByText("复制 SVG")).toBeDisabled();
  });
});

describe("QrCodeDialog computed styles", () => {
  function resolveVar(
    expression: string,
    vars: Record<string, string>
  ): string {
    return expression.replace(
      /var\(\s*(--[^,\s)]+)\s*(?:,\s*([^)]+))?\s*\)/g,
      (_match, name: string, fallback?: string) => {
        const key = name.trim();
        const resolved = vars[key];
        if (resolved !== undefined && resolved !== "") return resolved;
        return fallback ? fallback.trim() : "";
      }
    );
  }

  function readVar(name: string): string {
    return getComputedStyle(document.documentElement)
      .getPropertyValue(name)
      .trim();
  }

  afterEach(() => {
    document.documentElement.style.removeProperty("--radius-window");
  });

  it("button borderRadius follows --radius-window (14px liquid-glass)", async () => {
    mockInvoke.mockImplementation(async command => command === "get_history_qr"
      ? { image: MOCK_DATA_URL, summary: "Radius sample", content_sha256: DIGEST } : null);
    document.documentElement.style.setProperty("--radius-window", "14px");
    const target = makeTarget();
    const { container } = render(
      <QrCodeDialog target={target} onClose={vi.fn()} />
    );
    await screen.findByText("Radius sample");
    const btn = container.querySelector(
      ".qr-dialog__btn"
    ) as HTMLElement | null;
    expect(btn).not.toBeNull();
    const computedExpression = getComputedStyle(btn!).borderRadius;
    expect(computedExpression).toContain("var(--radius-window");
    const resolved = resolveVar(computedExpression, {
      "--radius-window": readVar("--radius-window"),
    });
    const radiusPx = parseFloat(resolved);
    expect(Number.isNaN(radiusPx)).toBe(false);
    expect(radiusPx.toFixed(2)).toBe("14.00");
  });
});

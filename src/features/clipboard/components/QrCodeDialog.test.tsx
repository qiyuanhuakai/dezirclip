import { describe, it, expect, vi, beforeEach, beforeAll, afterAll } from "vitest";
import { render, fireEvent, screen, waitFor } from "@testing-library/react";
import QrCodeDialog from "./QrCodeDialog";
import type { QrTarget } from "../controller/qrPreview";
import qrDialogCss from "./qrDialogCssLoader.mjs";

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
  let styleEl: HTMLStyleElement;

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

  beforeAll(() => {
    styleEl = document.createElement("style");
    styleEl.textContent = qrDialogCss;
    document.head.appendChild(styleEl);
  });

  afterAll(() => {
    styleEl.remove();
  });

  beforeEach(() => {
    document.documentElement.style.removeProperty("--radius-window");
  });

  it("button borderRadius follows --radius-window (14px liquid-glass)", () => {
    document.documentElement.style.setProperty("--radius-window", "14px");
    const target = makeTarget();
    const { container } = render(
      <QrCodeDialog target={target} onClose={vi.fn()} />
    );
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

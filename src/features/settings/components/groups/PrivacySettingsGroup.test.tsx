import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import PrivacySettingsGroup from "./PrivacySettingsGroup";

vi.mock("./PrivacySessionSection", () => ({ PrivacySessionSection: () => null }));
vi.mock("./PrivacyRulesManager", () => ({ default: () => null }));

vi.mock("../../../../shared/hooks/usePrivacySession", () => ({
    usePrivacySession: () => ({ phase: "ready", pending: false, snapshot: { session: { active: false } } }),
}));
vi.mock("../../../../shared/lib/privacySession", () => ({
    getMainSettingsInstance: () => "profile",
    subscribePrivacyInvalidation: () => () => {},
}));
const { invoke } = vi.hoisted(() => ({ invoke: vi.fn() }));
vi.mock("../../../../shared/lib/desktopInvoke", () => ({ invoke }));

function settings(save: (args: unknown) => Promise<void>) {
    invoke.mockImplementation((command, args) => {
        if (command === "get_platform_capabilities") {
            const available = { availability: { status: "available" } };
            return Promise.resolve({ native_wayland: true, read: available, write: available });
        }
        if (command === "get_clipboard_host_status") {
            return Promise.resolve({
                state: { service_instance_id: "profile", privacy_epoch: 5, history_revision: 0 },
                privacy: { active: false, privacy_epoch: 5 },
            });
        }
        if (command === "save_privacy_text") return save(args);
        throw new Error(command);
    });
    return {
        t: (key: string) => key,
        collapsed: false,
        onToggle: vi.fn(),
        LabelWithHint: ({ label }: { label: string }) => <span>{label}</span>,
        appSettings: { "app.excluded_source_apps": "Example Editor" },
        savePrivacyProtection: vi.fn(),
        savePrivacyDetectionKind: vi.fn(),
        privacyKindsOpen: false,
        setPrivacyKindsOpen: vi.fn(),
        privacyRulesOpen: false,
        setPrivacyRulesOpen: vi.fn(),
    };
}

describe("application exclusions", () => {
    it.each(["collapse", "hide", "unmount"])("saves the inline editor on %s without a blur", async (action) => {
        const save = vi.fn().mockResolvedValue(undefined);
        const props = settings(save);
        const view = render(<PrivacySettingsGroup {...props} />);
        fireEvent.change(screen.getByRole("textbox", { name: "excluded_source_apps" }), {
            target: { value: "Example Editor\nExample Browser" },
        });
        expect(save).not.toHaveBeenCalled();
        if (action === "collapse") view.rerender(<PrivacySettingsGroup {...props} collapsed />);
        else if (action === "hide") view.rerender(<PrivacySettingsGroup {...props} visible={false} />);
        else view.unmount();
        await waitFor(() => expect(save).toHaveBeenCalledWith({
            key: "app.excluded_source_apps", value: "Example Editor\nExample Browser", expectedValue: "Example Editor",
            expectedHostInstanceId: "profile", expectedEpoch: 5,
        }));
        expect(save).toHaveBeenCalledTimes(1);
    });

    it("keeps an edited list during a preference refresh and lets the user retry a failed save", async () => {
        const save = vi.fn().mockRejectedValueOnce(new Error("HistoryRevisionChanged")).mockResolvedValueOnce(undefined);
        const props = settings(save);
        const view = render(<PrivacySettingsGroup {...props} />);
        const editor = screen.getByRole("textbox", { name: "excluded_source_apps" });
        expect(await screen.findByText("wayland_source_exclusion_hint")).toBeVisible();
        fireEvent.change(editor, { target: { value: "" } });
        fireEvent.blur(editor);
        expect(await screen.findByRole("alert")).toBeVisible();

        view.rerender(<PrivacySettingsGroup {...props} appSettings={{ "app.excluded_source_apps": "Refreshed Editor" }} />);
        expect(editor).toHaveValue("");
        fireEvent.click(screen.getByRole("button", { name: "common_retry" }));
        await waitFor(() => expect(screen.queryByRole("alert")).not.toBeInTheDocument());
        expect(save.mock.calls.map(([args]) => [args.key, args.value, args.expectedValue])).toEqual([
            ["app.excluded_source_apps", "", "Example Editor"],
            ["app.excluded_source_apps", "", "Refreshed Editor"],
        ]);
    });
});

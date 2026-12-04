"""Run selected CI test contracts and require named successful executions."""

from collections import Counter
import os
from pathlib import Path
import re
import subprocess
import sys
import unittest

ROOT = Path(__file__).resolve().parents[1]
EXPLORER = "system_settings::explorer_restart_on_disposable_runner"
LEASE_PREFIX = "native_clipboard::private_windows::tests::disposable_native_"
LEASES = (LEASE_PREFIX + "image_publication", LEASE_PREFIX + "lifecycle")

CLI_REQUIRED = {
    "test_cli_e2e.RealCliTests": (
        "capabilities_are_lazy_local_and_do_not_start_native_workers",
        "raw_mime_and_json_preserve_unicode_crlf_and_trailing_newlines",
        "pagination_and_tag_filters_apply_before_the_result_limit",
        "search_modes_match_full_payload_beyond_two_thousand_characters",
        "export_import_preserves_full_long_text_and_html_payloads",
        "replace_import_removes_protected_leftovers_and_preserves_sparse_ids",
        "replace_rejects_unknown_backup_version_without_removing_originals",
        "sensitive_tags_and_untagged_encrypted_fields_are_not_exposed",
        "actual_stdio_mcp_is_readonly_bounded_and_excludes_sensitive_data",
    ),
    "test_native_mcp.NativeMcpTests": (
        "initialization_tools_and_invalid_arguments_leave_database_unopened",
        "real_history_is_bounded_private_and_readonly_through_stdio",
    ),
    "test_native_pick_shell.NativePickShellTests": (
        "external_picker_receives_safe_rows_and_restores_exact_text_for_each_backend",
        "external_picker_cancellation_errors_and_forged_output_never_return_payload",
        "picker_type_filter_is_applied_before_pagination",
        "all_generated_widgets_work_without_opening_history_or_python",
        "generated_defaults_quote_spaces_unicode_and_shell_metacharacters",
    ),
    "test_search_kind.RealSearchKindTests": ("mixed_types_filter_before_limit_and_nonzero_offset_in_all_modes",),
}
LINUX_CLI_REQUIRED = {
    "test_cli_e2e.RealCliTests": (
        "capabilities_verify_connection_and_do_not_guess_wayland_support",
        "invalid_x11_display_rejects_native_access_without_panicking",
    ),
    "test_native_bash_pty.NativeBashPtyTests": (
        "unicode_selection_leaves_the_cursor_before_the_original_suffix",
        "multiline_crlf_trailing_newlines_and_literal_shell_syntax_are_preserved",
        "cancellation_and_errors_keep_the_buffer_and_cursor_unchanged",
    ),
}
WINDOWS_CLI_REQUIRED = {
    "test_cli_e2e.RealCliTests": ("windows_tui_renders_and_returns_selected_content_through_a_redirect",),
    "test_native_pick_shell.NativePickShellTests": (
        "powershell_real_editor_inserts_literal_text_and_ignores_partial_error_output",
        "shell_widgets_open_builtin_tui_and_insert_without_submitting",
    ),
    "test_native_tui.NativeTuiPasteTests": (
        "bare_command_opens_tui_and_restores_terminal_on_exit",
        "search_paste_cannot_submit_then_delete_the_matching_entry",
        "tag_paste_needs_a_separate_enter_and_cannot_run_management_commands",
        "delete_paste_never_confirms_without_a_separate_human_enter",
        "fragmented_paste_at_top_level_is_one_ignored_event",
        "oversized_paste_drains_the_frame_and_restores_console_state_on_error",
        "input_error_in_a_prompt_is_fatal_before_a_delayed_escape_tail_can_act",
        "arrow_navigation_unicode_typing_and_lone_escape_still_work",
        "unterminated_osc_at_top_level_has_a_fatal_control_c_exit",
        "unterminated_osc_in_a_prompt_has_a_fatal_control_c_exit",
        "other_unterminated_control_strings_can_be_cancelled_in_every_context",
    ),
}


def require_named_successes(cases, observed):
    count = Counter(observed)
    missing = [case for case in cases if count[case] != 1]
    if missing:
        raise RuntimeError("Expected one successful execution for " + ", ".join(missing))


def require_rust_successes(cases, stdout):
    # --show-output keeps diagnostic output separate from the libtest records.
    records_section = re.split(r"^successes:|^failures:", stdout, maxsplit=1, flags=re.MULTILINE)[0]
    records = re.findall(r"^test ([A-Za-z0-9_:]+) \.\.\. ok[ \t]*$", records_section, re.MULTILINE)
    require_named_successes(cases, records)


def run_windows(name):
    if sys.platform != "win32":
        raise RuntimeError("This desktop test contract requires Windows")
    command = ["cargo", "test", "--locked", "--color", "never", "-p", "dzc-platform", "--lib"]
    if name == "explorer":
        expected = (EXPLORER,)
        command += [EXPLORER, "--", "--ignored", "--exact", "--show-output"]
    else:
        expected = LEASES
        command += ["--features", "ipc", LEASE_PREFIX, "--", "--ignored", "--show-output", "--test-threads=1"]
    result = subprocess.run(command, cwd=ROOT, stdout=subprocess.PIPE, text=True, encoding="utf-8", errors="replace")
    print(result.stdout, end="")
    result.check_returncode()
    require_rust_successes(expected, result.stdout)


class RecordedResult(unittest.TextTestResult):
    def __init__(self, *args, **kwargs):
        super().__init__(*args, **kwargs)
        self.passed = []

    def addSuccess(self, test):
        self.passed.append(test.id())
        super().addSuccess(test)


def integration_cases():
    groups = WINDOWS_CLI_REQUIRED if sys.platform == "win32" else LINUX_CLI_REQUIRED
    return [suite + ".test_" + method
            for group in (CLI_REQUIRED, groups)
            for suite, methods in group.items()
            for method in methods]


def run_integrations():
    binary = os.environ.get("DZC_TEST_BIN")
    if not binary or not Path(binary).is_file():
        raise RuntimeError("Standalone integrations require the exact built dzc executable")
    tests = unittest.defaultTestLoader.discover(str(ROOT / "integrations/tests"))
    result = unittest.TextTestRunner(verbosity=2, resultclass=RecordedResult).run(tests)
    if not result.wasSuccessful():
        raise RuntimeError("Standalone integration execution failed")
    required = integration_cases()
    require_named_successes(required, result.passed)
    print(f"Verified {len(required)} required Standalone integration cases")


if __name__ == "__main__":
    match sys.argv[1:]:
        case ["explorer" | "clipboard-leases" as mode]:
            run_windows(mode)
        case ["standalone-integrations"]:
            run_integrations()
        case _:
            raise SystemExit("Usage: check-ci-executions.py explorer|clipboard-leases|standalone-integrations")


use crate::paste_input::{self, Encoding, InputDriver};
use windows::Win32::Foundation::HWND;
use windows::Win32::System::Threading::AttachThreadInput;
use windows::Win32::UI::Input::KeyboardAndMouse::{
    GetAsyncKeyState, MapVirtualKeyW, SendInput, INPUT, INPUT_0, INPUT_KEYBOARD, KEYBDINPUT,
    KEYBD_EVENT_FLAGS, KEYEVENTF_EXTENDEDKEY, KEYEVENTF_KEYUP, KEYEVENTF_SCANCODE,
    KEYEVENTF_UNICODE, MAPVK_VK_TO_VSC, VIRTUAL_KEY,
};
use windows::Win32::UI::WindowsAndMessaging::GetWindowThreadProcessId;

pub fn is_system_focus_window(hwnd: HWND) -> bool {
    if hwnd.0.is_null() {
        return true;
    }

    let mut class_name = [0u16; 256];
    let len = unsafe { windows::Win32::UI::WindowsAndMessaging::GetClassNameW(hwnd, &mut class_name) };
    let class_str = if len > 0 {
        String::from_utf16_lossy(&class_name[..len as usize])
    } else {
        String::new()
    };

    matches!(
        class_str.as_str(),
        // Taskbar / tray / shell surfaces (these should NOT receive paste)
        "Shell_TrayWnd"
            | "Shell_SecondaryTrayWnd"
            | "TrayNotifyWnd"
            | "NotifyIconOverflowWindow"
            | "ReBarWindow32"
            | "MSTaskSwWClass"
            // Note: Progman and WorkerW (desktop windows) are intentionally NOT filtered
            // because users may need to paste when renaming files on the desktop
            | "Button"
            // System UI overlays that should NOT receive paste
            | "ImmersiveLauncher"
            | "ShellExperienceHost"
            | "TaskSwitcherWnd"
            | "MultitaskingViewFrame" // Note: Windows.UI.Core.CoreWindow, SearchUI, Cortana, XamlExplorerHostIslandWindow,
                                      // and ApplicationFrameWindow are intentionally NOT filtered because users may need
                                      // to paste in Windows search box and other UWP app input fields
    )
}

/// The same original window and process identity must remain valid throughout input.
pub trait InputTarget {
    fn is_current(&self) -> bool;
    fn windows_handle(&self) -> HWND;
    fn windows_identity_current(&self) -> bool;
}

// Keep target identification and same-process control checks in the platform adapter.
fn focused_control(target: &dyn InputTarget) -> Option<(HWND,String)> {
    use windows::Win32::UI::WindowsAndMessaging::*;
    if !target.is_current(){return None}
    unsafe {
        let mut pid=0;
        let tid=GetWindowThreadProcessId(target.windows_handle(),Some(&mut pid));
        let mut gui=GUITHREADINFO{cbSize:std::mem::size_of::<GUITHREADINFO>() as u32,..Default::default()};
        GetGUIThreadInfo(tid,&mut gui).ok()?;
        let hwnd=gui.hwndFocus;
        let mut owner=0;
        if hwnd.0.is_null() || GetWindowThreadProcessId(hwnd,Some(&mut owner))!=tid || owner!=pid ||
            GetAncestor(hwnd,GA_ROOT)!=GetAncestor(target.windows_handle(),GA_ROOT) {return None}
        let mut class=[0u16;256];
        let n=GetClassNameW(hwnd,&mut class);
        Some((hwnd,String::from_utf16_lossy(&class[..n as usize]).to_ascii_lowercase()))
    }
}

/// The application picker and the paste resolver must agree on the stored
/// identifier. Never expose a window title or the full executable path.
pub(crate) fn paste_application(hwnd: HWND) -> Option<String> {
    use windows::Win32::System::Threading::*;
    use windows::core::PWSTR;

    let name = unsafe {
        let mut pid = 0;
        GetWindowThreadProcessId(hwnd, Some(&mut pid));
        OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
            .ok()
            .and_then(|handle| {
                let mut buffer = [0u16; 1024];
                let mut len = buffer.len() as u32;
                let result = QueryFullProcessImageNameW(
                    handle, PROCESS_NAME_WIN32, PWSTR(buffer.as_mut_ptr()), &mut len,
                );
                let _ = windows::Win32::Foundation::CloseHandle(handle);
                result.ok().map(|_| String::from_utf16_lossy(&buffer[..len as usize]))
            })?
    };
    name.rsplit('\\').next().map(str::to_owned)
}

pub fn resolve(
    target: &dyn InputTarget,
    setting: &str,
    kind: &str,
    text: Option<&str>,
    preferences: impl FnOnce() -> dzc_core::api::DesktopStartupPreferences,
) -> crate::paste::PastePlan {
    use crate::paste::{Channels, Desktop, PasteResolver};
    let name = paste_application(target.windows_handle()).unwrap_or_default();
    let app = name.as_str();
    let control = focused_control(target);
    let class = control.as_ref().map(|(_, s)| s.as_str()).unwrap_or_default();
    let direct = class == "edit" || class.starts_with("richedit");
    // An engine window is a useful hint. A normal edit control embedded in
    // that window should still receive a single paste, including newlines.
    let game = !direct && (matches!(class, "unitywndclass" | "unrealwindow")
        || matches!(app.to_ascii_lowercase().as_str(), "minecraft.windows.exe" | "robloxplayerbeta.exe"));
    let caps = Channels {
        shortcut: Desktop::Windows.eligible_shortcut(setting, app, preferences).is_some(),
        keyboard: true,
        direct,
        special: control.is_some(),
        game_input: game && text.is_some_and(crate::paste::safe_auto_typing),
    };
    PasteResolver::resolve(Desktop::Windows, setting, app, kind, caps)
}

fn send_control(target:&dyn InputTarget,method:&str,content:Option<&str>)->Result<(),String>{
    use windows::Win32::{Foundation::{WPARAM,LPARAM},UI::WindowsAndMessaging::*};
    let failed=||"Paste control unavailable".to_owned();
    let (hwnd,class)=focused_control(target).ok_or_else(failed)?;
    let mut buffer=Vec::new();
    let (message,w,l)=if method=="direct"{
        if class!="edit" && !class.starts_with("richedit"){return Err(failed())}
        let text=content.filter(|s|!s.contains('\0')).ok_or_else(failed)?;
        buffer.extend(text.encode_utf16().chain([0]));
        (0x00c2,WPARAM(1),LPARAM(buffer.as_ptr() as isize)) // EM_REPLACESEL
    }else{(0x0302,WPARAM(0),LPARAM(0))}; // WM_PASTE
    if focused_control(target).map(|v|v.0)!=Some(hwnd){return Err(failed())}
    let result=unsafe{SendMessageTimeoutW(hwnd,message,w,l,SMTO_ABORTIFHUNG|SMTO_ERRORONEXIT,1000,None)};
    if result.0==0 {Err("Paste delivery unconfirmed".into())}else{Ok(())}
}

pub fn send_paste(target: &dyn InputTarget, method: &str, content: Option<&str>, content_type: Option<&str>) -> Result<(), String> {
    if matches!(method,"direct"|"special"){return send_control(target,method,content)}
    if method=="manual"{return Err("ManualPasteRequired".into())}
    let mut driver = NativeInput { target, text_context: None, scan_codes: Vec::new() };
    paste_input::send_paste(&mut driver, method, content, content_type).map_err(|error| error.to_string())
}
pub fn release_window_keys(target: &dyn InputTarget) -> Result<(), String> {
    let mut driver = NativeInput { target, text_context: None, scan_codes: Vec::new() };
    paste_input::release_window_keys(&mut driver).map_err(|error| error.to_string())
}

pub fn alt_is_down() -> bool { unsafe { GetAsyncKeyState(0x12) < 0 } }

pub fn restore_held_alt(target: &dyn InputTarget, held: bool) -> Result<(), String> {
    if !held { return Ok(()); }
    if !target.is_current() { return Err(paste_input::PasteError::ForegroundChanged.to_string()); }
    let input = INPUT { r#type: INPUT_KEYBOARD, Anonymous: INPUT_0 { ki: KEYBDINPUT {
        wVk: VIRTUAL_KEY(0x12), ..Default::default()
    } } };
    let accepted = unsafe { SendInput(&[input], std::mem::size_of::<INPUT>() as i32) };
    let same_target = target.is_current();
    if accepted != 1 { return Err(paste_input::PasteError::InputRejected { expected: 1, accepted: accepted as usize }.to_string()); }
    if !same_target { return Err(paste_input::PasteError::ForegroundChanged.to_string()); }
    Ok(())
}

struct NativeInput<'a> {
    target: &'a dyn InputTarget,
    text_context: Option<(HWND, GameModeThreadContext, GameModeImeContext)>,
    scan_codes: Vec<(u16, u16)>,
}
impl NativeInput<'_> {
    fn scan(&mut self, key: u16) -> u16 {
        if let Some((_, scan)) = self.scan_codes.iter().find(|(vk, _)| *vk == key) { return *scan; }
        let scan = unsafe { MapVirtualKeyW(key as u32, MAPVK_VK_TO_VSC) as u16 };
        self.scan_codes.push((key, scan));
        scan
    }
}
impl InputDriver for NativeInput<'_> {
    fn send(&mut self, inputs: &[paste_input::Input]) -> usize {
        let inputs: Vec<_> = inputs.iter().map(|input| {
            let mut flags = if input.up { KEYEVENTF_KEYUP } else { KEYBD_EVENT_FLAGS(0) };
            let (vk, scan) = match input.encoding {
                Encoding::Virtual => (VIRTUAL_KEY(input.key), 0),
                Encoding::Unicode => { flags |= KEYEVENTF_UNICODE; (VIRTUAL_KEY(0), input.key) }
                Encoding::Scan | Encoding::ScanWithVirtual | Encoding::ExtendedScan => {
                    flags |= KEYEVENTF_SCANCODE;
                    if input.encoding == Encoding::ExtendedScan { flags |= KEYEVENTF_EXTENDEDKEY; }
                    let vk = if input.encoding == Encoding::Scan { VIRTUAL_KEY(0) } else { VIRTUAL_KEY(input.key) };
                    (vk, self.scan(input.key))
                }
            };
            INPUT { r#type: INPUT_KEYBOARD, Anonymous: INPUT_0 { ki: KEYBDINPUT { wVk: vk, wScan: scan, dwFlags: flags, ..Default::default() } } }
        }).collect();
        unsafe { SendInput(&inputs, std::mem::size_of::<INPUT>() as i32) as usize }
    }
    fn pause(&mut self, millis: u64) { std::thread::sleep(std::time::Duration::from_millis(millis)); }
    fn key_is_down(&self, key: u16) -> bool { unsafe { GetAsyncKeyState(key as i32) < 0 } }
    fn begin_text(&mut self) -> bool {
        if !self.target.is_current() { return false; }
        unsafe {
            let target = self.target.windows_handle();
            self.text_context = Some((target, attach_game_mode_thread(target), setup_game_mode_ime(target)));
        }
        if self.target.is_current() { true } else { self.end_text(); false }
    }
    fn same_target(&self) -> bool {
        self.target.is_current()
    }
    fn end_text(&mut self) {
        if let Some((target, thread, ime)) = self.text_context.take() {
            unsafe { restore_game_mode_ime(self.target, target, &ime); restore_game_mode_thread(&thread); }
        }
    }
}
impl Drop for NativeInput<'_> { fn drop(&mut self) { self.end_text(); } }

struct GameModeThreadContext {
    current_thread: u32,
    target_thread: u32,
    attached: bool,
}

struct GameModeImeContext {
    has_himc: bool,
    himc: windows::Win32::UI::Input::Ime::HIMC,
    ime_open: bool,
    ime_conv: windows::Win32::UI::Input::Ime::IME_CONVERSION_MODE,
    ime_sentence: windows::Win32::UI::Input::Ime::IME_SENTENCE_MODE,
}

unsafe fn attach_game_mode_thread(target_hwnd: HWND) -> GameModeThreadContext {
    let target_thread = GetWindowThreadProcessId(target_hwnd, None);
    let current_thread = windows::Win32::System::Threading::GetCurrentThreadId();
    let mut attached = false;
    if target_thread != 0 && target_thread != current_thread {
        if AttachThreadInput(current_thread, target_thread, true).as_bool() {
            attached = true;
        }
    }
    GameModeThreadContext {
        current_thread,
        target_thread,
        attached,
    }
}

unsafe fn restore_game_mode_thread(ctx: &GameModeThreadContext) {
    if ctx.attached {
        let _ = AttachThreadInput(ctx.current_thread, ctx.target_thread, false);
    }
}

unsafe fn setup_game_mode_ime(target_hwnd: HWND) -> GameModeImeContext {
    use windows::Win32::UI::Input::Ime::{
        ImmGetContext, ImmGetConversionStatus, ImmGetOpenStatus, ImmSetConversionStatus,
        ImmSetOpenStatus, IME_CMODE_ALPHANUMERIC, IME_CONVERSION_MODE, IME_SENTENCE_MODE,
        IME_SMODE_NONE,
    };
    let himc = ImmGetContext(target_hwnd);
    let mut ime_open = false;
    let mut ime_conv = IME_CONVERSION_MODE(0);
    let mut ime_sentence = IME_SENTENCE_MODE(0);
    let mut has_himc = false;
    if !himc.0.is_null() {
        has_himc = true;
        ime_open = ImmGetOpenStatus(himc).as_bool();
        let _ = ImmGetConversionStatus(himc, Some(&mut ime_conv), Some(&mut ime_sentence));
        if ime_open {
            let _ = ImmSetOpenStatus(himc, false);
        }
        let _ = ImmSetConversionStatus(himc, IME_CMODE_ALPHANUMERIC, IME_SMODE_NONE);
    }
    GameModeImeContext {
        has_himc,
        himc,
        ime_open,
        ime_conv,
        ime_sentence,
    }
}

unsafe fn restore_game_mode_ime(target: &dyn InputTarget, target_hwnd: HWND, ctx: &GameModeImeContext) {
    use windows::Win32::UI::Input::Ime::{
        ImmGetContext, ImmReleaseContext, ImmSetConversionStatus, ImmSetOpenStatus,
    };
    if ctx.has_himc {
        paste_input::restore_borrowed_ime(ctx.himc,
            || target.windows_handle() == target_hwnd && target.windows_identity_current(),
            || { let current = ImmGetContext(target_hwnd); (!current.0.is_null()).then_some(current) },
            |context| {
                let _ = ImmSetConversionStatus(context, ctx.ime_conv, ctx.ime_sentence);
                if ctx.ime_open { let _ = ImmSetOpenStatus(context, true); }
            },
            |context| { let _ = ImmReleaseContext(target_hwnd, context); });
    }
}

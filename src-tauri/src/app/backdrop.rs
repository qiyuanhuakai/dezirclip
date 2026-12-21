//! A clipped compositor underlay below the WebView. The web surface owns
//! color, lighting and opacity. No desktop pixels are copied into WebView2.

use libloading::os::windows::{Library, LOAD_LIBRARY_SEARCH_SYSTEM32};
use std::{cell::RefCell, collections::HashMap, ffi::c_void};
use tauri::{WebviewWindow, WindowEvent};
use windows::{
    core::{Error, Interface, Result, BOOL, HRESULT},
    System::{DispatcherQueue, DispatcherQueueController},
    Win32::{
        Foundation::{E_NOTIMPL, HWND, RECT},
        Graphics::Dwm::{DwmSetWindowAttribute, DWMWA_USE_HOSTBACKDROPBRUSH},
        System::WinRT::{
            Composition::ICompositorDesktopInterop, DispatcherQueueOptions, DQTAT_COM_NONE,
            DQTYPE_THREAD_CURRENT,
        },
        UI::WindowsAndMessaging::{
            GetClientRect, GetWindowLongW, SetWindowLongW, SetWindowPos, GWL_STYLE,
            SWP_FRAMECHANGED, SWP_NOACTIVATE, SWP_NOMOVE, SWP_NOSIZE, SWP_NOZORDER,
            WS_CLIPCHILDREN,
        },
    },
    UI::Composition::{
        CompositionRoundedRectangleGeometry, Compositor, Desktop::DesktopWindowTarget, SpriteVisual,
    },
};

// The dispatcher and visuals are apartment-bound. Creation, window events
// and destruction run on Tauri's UI thread.
thread_local! {
    static QUEUE: RefCell<Option<(DispatcherQueueController, Library)>> = const { RefCell::new(None) };
    static SURFACES: RefCell<HashMap<String, Surface>> = RefCell::new(HashMap::new());
}

// A load-time import would prevent the entire app from starting on builds
// predating CreateDispatcherQueueController, even when using another theme.
fn ensure_queue() -> Result<()> {
    if DispatcherQueue::GetForCurrentThread().is_ok() {
        return Ok(());
    }
    type CreateQueue =
        unsafe extern "system" fn(DispatcherQueueOptions, *mut *mut c_void) -> HRESULT;
    let unavailable = |e: libloading::Error| Error::new(E_NOTIMPL, e.to_string());
    // SAFETY: Only the system DLL is searched. The signature is that of
    // DispatcherQueue.h. Keep the module loaded until the COM reference drops.
    unsafe {
        let dll = Library::load_with_flags("CoreMessaging.dll", LOAD_LIBRARY_SEARCH_SYSTEM32)
            .map_err(unavailable)?;
        let create = dll
            .get::<CreateQueue>(b"CreateDispatcherQueueController\0")
            .map_err(unavailable)?;
        let options = DispatcherQueueOptions {
            dwSize: size_of::<DispatcherQueueOptions>() as u32,
            threadType: DQTYPE_THREAD_CURRENT,
            apartmentType: DQTAT_COM_NONE,
        };
        let mut raw = std::ptr::null_mut();
        create(options, &mut raw).ok()?;
        if raw.is_null() {
            return Err(Error::from_hresult(E_NOTIMPL));
        }
        let queue = DispatcherQueueController::from_raw(raw);
        QUEUE.with(|q| q.replace(Some((queue, dll))));
    }
    Ok(())
}

struct Surface {
    hwnd: HWND,
    compositor: Compositor,
    target: DesktopWindowTarget,
    visual: SpriteVisual,
    clip: CompositionRoundedRectangleGeometry,
    radius: f32,
    scale: f32,
    restore_clip: bool,
}

// The WebView child fills the host. Clipping it out would also discard
// everything painted by the lower composition target.
fn clip_children(hwnd: HWND, enable: bool) -> bool {
    unsafe {
        let flags = GetWindowLongW(hwnd, GWL_STYLE);
        let mask = WS_CLIPCHILDREN.0 as i32;
        if flags == 0 || (flags & mask != 0) == enable {
            return false;
        }
        SetWindowLongW(hwnd, GWL_STYLE, flags ^ mask);
        let _ = SetWindowPos(
            hwnd,
            None,
            0,
            0,
            0,
            0,
            SWP_NOACTIVATE | SWP_NOMOVE | SWP_NOSIZE | SWP_NOZORDER | SWP_FRAMECHANGED,
        );
        true
    }
}

fn host_brush(hwnd: HWND, enable: bool) -> Result<()> {
    let value = BOOL::from(enable);
    unsafe {
        DwmSetWindowAttribute(
            hwnd,
            DWMWA_USE_HOSTBACKDROPBRUSH,
            (&raw const value).cast(),
            4,
        )
    }
}

impl Surface {
    fn new(hwnd: HWND, radius: f32, scale: f32) -> Result<Self> {
        ensure_queue()?;
        let compositor = Compositor::new()?;
        let interop: ICompositorDesktopInterop = compositor.cast()?;
        let visual = compositor.CreateSpriteVisual()?;
        visual.SetBrush(&compositor.CreateHostBackdropBrush()?)?;
        let clip = compositor.CreateRoundedRectangleGeometry()?;
        visual.SetClip(&compositor.CreateGeometricClipWithGeometry(&clip)?)?;
        let target = unsafe { interop.CreateDesktopWindowTarget(hwnd, false)? };
        let restore_clip = clip_children(hwnd, false);
        let surface = Self {
            hwnd,
            compositor,
            target,
            visual,
            clip,
            radius,
            scale,
            restore_clip,
        };
        surface.resize()?;
        surface.target.SetRoot(&surface.visual)?;
        Ok(surface)
    }

    fn resize(&self) -> Result<()> {
        let mut bounds = RECT::default();
        unsafe { GetClientRect(self.hwnd, &mut bounds)? };
        let mut size = self.visual.Size()?;
        size.X = bounds.right as f32;
        size.Y = bounds.bottom as f32;
        let mut corner = size;
        corner.X = (self.radius * self.scale).min(size.X.min(size.Y) / 2.);
        corner.Y = corner.X;
        self.clip.SetCornerRadius(corner)?;
        self.clip.SetSize(size)?;
        self.visual.SetSize(size)
    }
}

impl Drop for Surface {
    fn drop(&mut self) {
        let _ = self.target.Close();
        let _ = self.compositor.Close();
        let _ = host_brush(self.hwnd, false);
        if self.restore_clip {
            clip_children(self.hwnd, true);
        }
    }
}

pub(crate) fn apply(window: &WebviewWindow, radius: Option<f32>) {
    if windows_version::OsVersion::current().build < 22000 {
        return;
    }
    let owner = window.clone();
    let _ = window.run_on_main_thread(move || {
        let Ok(handle) = owner.hwnd() else { return };
        let hwnd = HWND(handle.0 as _);
        let label = owner.label();
        if SURFACES.with_borrow(|m| {
            m.get(label)
                .is_some_and(|s| s.hwnd == hwnd && Some(s.radius) == radius)
        }) {
            return;
        }
        // SetWindowPos can dispatch a resize synchronously. Never hold the
        // registry borrow while attaching or detaching the visual.
        drop(SURFACES.with_borrow_mut(|surfaces| surfaces.remove(label)));
        let Some(radius) = radius else { return };
        let scale = owner.scale_factor().unwrap_or(1.) as f32;
        match host_brush(hwnd, true).and_then(|()| Surface::new(hwnd, radius, scale)) {
            Ok(surface) => {
                SURFACES.with_borrow_mut(|m| m.insert(label.to_owned(), surface));
                let _ = owner
                    .eval("document.documentElement.removeAttribute('data-backdrop-unavailable')");
            }
            Err(error) => {
                let _ = host_brush(hwnd, false);
                let _ = owner
                    .eval("document.documentElement.setAttribute('data-backdrop-unavailable', '')");
                crate::warn!("[theme] Unable to composite the window background: {error}");
            }
        }
    });
}

pub(crate) fn window_event(label: &str, event: &WindowEvent) {
    match event {
        WindowEvent::Destroyed => drop(SURFACES.with_borrow_mut(|m| m.remove(label))),
        WindowEvent::Resized(_) | WindowEvent::ScaleFactorChanged { .. } => {
            SURFACES.with_borrow_mut(|m| {
                if let Some(surface) = m.get_mut(label) {
                    if let WindowEvent::ScaleFactorChanged { scale_factor, .. } = event {
                        surface.scale = *scale_factor as f32;
                    }
                    let _ = surface.resize();
                }
            });
        }
        _ => {}
    }
}

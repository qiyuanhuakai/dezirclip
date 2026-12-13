// Native registration is owned by the launcher on macOS.
type Wake = Box<dyn Fn() -> PlatformResult<()> + Send + Sync>;
#[derive(Default)]
struct Control {
    cancelled: AtomicBool,
    armed: AtomicBool,
    running: AtomicBool,
    wake: Mutex<Option<Wake>>,
}
struct ClearOnExit(Arc<Control>);
impl Drop for ClearOnExit {
    fn drop(&mut self) {
        self.0.clear();
    }
}
impl Control {
    fn cancelled(&self) -> bool {
        self.cancelled.load(Ordering::Acquire)
    }
    fn install(&self, wake: Wake) -> PlatformResult<()> {
        let mut slot = self.wake.lock().map_err(|_| failed())?;
        *slot = Some(wake);
        if self.cancelled() {
            if let Some(wake) = &*slot {
                wake()?;
            }
        }
        Ok(())
    }
    fn clear(&self) {
        self.armed.store(false, Ordering::Release);
        self.running.store(false, Ordering::Release);
        if let Ok(mut slot) = self.wake.lock() {
            *slot = None;
        }
    }
    fn cancel(&self) -> PlatformResult<()> {
        self.armed.store(false, Ordering::Release);
        self.cancelled.store(true, Ordering::Release);
        if let Some(wake) = &*self.wake.lock().map_err(|_| failed())? {
            wake()?;
        }
        Ok(())
    }
    fn pressed(&self, callback: &mut dyn FnMut()) {
        if self.armed.load(Ordering::Acquire) && !self.cancelled() {
            callback();
        }
    }
}

struct Registration {
    control: Arc<Control>,
    done: mpsc::Receiver<()>,
    worker: Option<std::thread::JoinHandle<PlatformResult<()>>>,
}
impl Registration {
    fn stop_with_timeout(&mut self, timeout: Duration) -> PlatformResult<()> {
        if self.worker.is_none() {
            return Ok(());
        }
        // The armed gate closes even if the native wake fails or a callback is slow.
        let _wake = self.control.cancel();
        if self.done.recv_timeout(timeout).is_err()
            && !self
                .worker
                .as_ref()
                .is_some_and(|worker| worker.is_finished())
        {
            return Err(failed());
        }
        self.worker
            .take()
            .expect("worker remains owned until join")
            .join()
            .map_err(|_| failed())?
    }
}
impl ShortcutRegistration for Registration {
    fn unregister(&mut self) -> PlatformResult<()> {
        self.stop_with_timeout(Duration::from_secs(5))
    }
}
impl Drop for Registration {
    fn drop(&mut self) {
        let _ = self.unregister();
    }
}

#[derive(Default)]
struct State {
    registrations: Mutex<Vec<Weak<Control>>>,
    // Failed startup does not discard a worker whose stop has not been confirmed.
    pending: Mutex<Vec<Registration>>,
}
#[derive(Default, Clone)]
pub struct NativeShortcutProvider {
    state: Arc<State>,
}

impl NativeShortcutProvider {
    fn active(&self) -> bool {
        self.state
            .registrations
            .lock()
            .map(|mut entries| {
                entries.retain(|entry| entry.strong_count() > 0);
                entries
                    .iter()
                    .filter_map(Weak::upgrade)
                    .any(|control| control.running.load(Ordering::Acquire))
            })
            .unwrap_or(false)
    }
    /// Drains only failed-startup workers; successful registrations are caller owned.
    pub fn drain_failed_registrations(&self) -> PlatformResult<()> {
        let mut pending = self.state.pending.lock().map_err(|_| failed())?;
        let mut result = Ok(());
        let mut index = 0;
        while index < pending.len() {
            if let Err(error) = pending[index].unregister() {
                result = Err(error);
                index += 1;
            } else {
                pending.remove(index);
            }
        }
        result
    }
    fn start(
        &self,
        run: impl FnOnce(Arc<Control>, mpsc::SyncSender<PlatformResult<()>>) -> PlatformResult<()>
            + Send
            + 'static,
    ) -> PlatformResult<Box<dyn ShortcutRegistration>> {
        let control = Arc::new(Control::default());
        self.state
            .registrations
            .lock()
            .map_err(|_| failed())?
            .push(Arc::downgrade(&control));
        let worker_control = control.clone();
        let (ready_tx, ready) = mpsc::sync_channel(1);
        let (done_tx, done) = mpsc::sync_channel(1);
        let worker = std::thread::Builder::new()
            .name("native-shortcut".into())
            .spawn(move || {
                let _cleanup = ClearOnExit(worker_control.clone());
                let result = run(worker_control.clone(), ready_tx.clone());
                worker_control.clear();
                let _ = ready_tx.try_send(Err(result.clone().err().unwrap_or_else(failed)));
                let _ = done_tx.send(());
                result
            })
            .map_err(|_| failed())?;
        let mut registration = Registration {
            control: control.clone(),
            done,
            worker: Some(worker),
        };
        match ready.recv_timeout(Duration::from_secs(5)) {
            Ok(Ok(()))
                if !control.cancelled()
                    && !registration
                        .worker
                        .as_ref()
                        .is_some_and(|worker| worker.is_finished()) =>
            {
                control.armed.store(true, Ordering::Release);
                Ok(Box::new(registration))
            }
            result => {
                let error = match result {
                    Ok(Err(error)) => error,
                    _ => failed(),
                };
                if registration.unregister().is_err() {
                    self.state
                        .pending
                        .lock()
                        .map_err(|_| failed())?
                        .push(registration);
                }
                Err(error)
            }
        }
    }
}
impl ShortcutProvider for NativeShortcutProvider {
    fn capability(&self) -> CapabilityState {
        #[cfg(target_os = "windows")]
        let state = CapabilityState::available("win32-register-hotkey", self.active())
            .with_probe("native_registration_required");
        #[cfg(target_os = "linux")]
        let state = if crate::wayland::service_disabled("global_shortcut") {
            CapabilityState::unsupported(
                "linux-shortcut-disabled",
                UnsupportedReason::DisabledByConfiguration,
            )
        } else if crate::wayland::requested() {
            CapabilityState::unsupported(
                "wayland-global-shortcut-not-attached",
                UnsupportedReason::AdapterUnavailable,
            )
            .with_probe("no_authorized_portal_session")
        } else {
            x11::probe(self.active())
        };
        state
    }
    fn register(
        &self,
        shortcut: &Shortcut,
        mut pressed: Box<dyn FnMut() + Send>,
    ) -> PlatformResult<Box<dyn ShortcutRegistration>> {
        let chord = parse(&shortcut.accelerator)?;
        #[cfg(target_os = "linux")]
        if crate::wayland::service_disabled("global_shortcut") {
            return Err(unsupported(UnsupportedReason::DisabledByConfiguration));
        }
        #[cfg(target_os = "linux")]
        if crate::wayland::requested() {
            return Err(unsupported(UnsupportedReason::AdapterUnavailable));
        }
        self.start(move |control, ready| {
            #[cfg(target_os = "windows")]
            {
                windows::run(chord, control, ready, &mut pressed)
            }
            #[cfg(target_os = "linux")]
            {
                x11::run(chord, control, ready, &mut pressed)
            }
        })
    }
}

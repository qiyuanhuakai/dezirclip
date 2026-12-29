//! Two real X clients, a disposable desktop connection and an independent
//! listener for the EWMH request. Only run under the private Xvfb fixture.
use super::*;
use serde_json::{json, Value};
use std::{
    io::{BufRead, BufReader},
    process::{Child, Command, Stdio},
    time::Duration,
};
use x11rb::{
    connection::Connection,
    protocol::{xproto::*, Event},
    rust_connection::RustConnection,
    wrapper::ConnectionExt as _,
    CURRENT_TIME,
};
type ResultOf<T> = Result<T, Box<dyn Error>>;
pub(super) struct Window(pub Child, pub u32);
impl Window {
    pub(super) fn start(exe: &Path, method: &str, text: &str) -> ResultOf<Self> {
        let mut w = Self(
            Command::new(exe)
                .args([method, text])
                .stdout(Stdio::piped())
                .spawn()?,
            0,
        );
        let mut line = String::new();
        BufReader::new(w.0.stdout.as_mut().ok_or("fixture stdout")?).read_line(&mut line)?;
        w.1 = line
            .trim()
            .strip_prefix("READY ")
            .ok_or("missing target window")?
            .parse()?;
        Ok(w)
    }
}
impl Drop for Window {
    fn drop(&mut self) {
        let _ = self.0.kill();
        let _ = self.0.wait();
    }
}

struct Desktop {
    conn: RustConnection,
    root: u32,
    window: u32,
    active: u32,
}
impl Desktop {
    fn new() -> ResultOf<Self> {
        let (conn, screen) = x11rb::connect(None)?;
        let root = conn.setup().roots[screen].root;
        let window = conn.generate_id()?;
        conn.create_window(
            0,
            window,
            root,
            0,
            0,
            20,
            20,
            0,
            WindowClass::INPUT_OUTPUT,
            0,
            &CreateWindowAux::new(),
        )?
        .check()?;
        conn.map_window(window)?.check()?;
        let active = conn
            .intern_atom(false, b"_NET_ACTIVE_WINDOW")?
            .reply()?
            .atom;
        Ok(Self {
            conn,
            root,
            window,
            active,
        })
    }
    fn focused(&self) -> ResultOf<u32> {
        Ok(self.conn.get_input_focus()?.reply()?.focus)
    }
    fn activate(&self, id: u32) -> ResultOf<()> {
        self.conn
            .set_input_focus(InputFocus::PARENT, id, CURRENT_TIME)?
            .check()?;
        if self.focused()? != id {
            return Err("fixture did not acquire focus".into());
        }
        Ok(())
    }
    fn advertise(&self, id: u32) -> ResultOf<()> {
        self.conn
            .change_property32(
                PropMode::REPLACE,
                self.root,
                self.active,
                AtomEnum::WINDOW,
                &[id],
            )?
            .check()?;
        Ok(())
    }
    async fn begin(
        &self,
        client: &mut Client,
        base: &Value,
        destination: u32,
        id: i64,
    ) -> ResultOf<QuickPasteParams> {
        self.activate(destination)?;
        let ticket: QuickTicket = client
            .call(Method::DesktopQuickBegin, base, "QuickTicket")
            .await?;
        self.activate(self.window)?;
        Ok(QuickPasteParams {
            service_instance_id: ticket.state.service_instance_id,
            expected_epoch: ticket.state.privacy_epoch,
            token: ticket.token,
            id,
            expected_history_revision: ticket.state.history_revision,
        })
    }
    async fn wait_activation(&self, id: u32) -> ResultOf<()> {
        loop {
            if let Some(Event::ClientMessage(message)) = self.conn.poll_for_event()? {
                if message.type_ == self.active && message.window == id {
                    return Ok(());
                }
            }
            tokio::time::sleep(Duration::from_millis(2)).await;
        }
    }
}

impl Drop for Desktop {
    fn drop(&mut self) {
        if let Ok(cookie) = self.conn.delete_property(self.root, self.active) {
            let _ = cookie.check();
        }
    }
}

async fn rejected(
    client: &mut Client,
    request: &QuickPasteParams,
    code: WireErrorCode,
) -> ResultOf<()> {
    let e = client
        .call::<OperationResult>(Method::DesktopQuickPaste, request, "OperationResult")
        .await
        .err()
        .ok_or("quick paste unexpectedly succeeded")?;
    if e.kind() != std::io::ErrorKind::PermissionDenied
        || e.to_string() != serde_json::to_string(&code)?
    {
        return Err(format!("expected {code:?}, got {e}").into());
    }
    Ok(())
}

pub(super) async fn exercise_focus(
    database: &Path,
    target: &Path,
    pid: Option<u32>,
) -> ResultOf<()> {
    let endpoint = controller::endpoint(database)?;
    let mut client = Client::control(&endpoint, ClientRole::Desktop).await?;
    let mut stranger = Client::control(&endpoint, ClientRole::Desktop).await?;
    if pid.is_none() || client.peer.pid() != pid || stranger.peer.pid() != pid {
        return Err("Service peer changed".into());
    }
    let state = &client.hello.state;
    let base = json!({"service_instance_id":state.service_instance_id,"expected_epoch":state.privacy_epoch});
    let text = "Quick focus fixture";
    let path = database.with_file_name("focus.json");
    std::fs::write(
        &path,
        serde_json::to_vec(&json!({"version":"dezirclip-export-v2","exported_at":1,
        "entries":[{"id":42,"content_type":"text","content":text,"created_at":1,"updated_at":1}]}))?,
    )?;
    let mut import = base.clone();
    import["mode"] = "merge".into();
    import["path"] = json!(path);
    let _: BackupImportResult = client
        .call(Method::DesktopBackupImport, import, "BackupImportResult")
        .await?;
    for (key, val) in [
        ("app.delete_after_paste", "false"),
        ("app.paste_method", "shift_insert"),
    ] {
        let mut set = base.clone();
        set["key"] = key.into();
        set["value"] = val.into();
        let _: OperationResult = client
            .call(Method::DesktopQueueConfigure, set, "OperationResult")
            .await?;
    }
    let desc: BodySnapshot = client
        .call(
            Method::DesktopHistoryPage,
            json!({"query":text,"limit":1,"offset":0}),
            "BodySnapshot",
        )
        .await?;
    let page: DesktopEntries = client.read_snapshot(desc, "DesktopEntries").await?;
    let id = page.entries.first().ok_or("focus fixture missing")?.id;
    let ui = Desktop::new()?;
    let mut destination = Window::start(target, "shift_insert", text)?;
    let xid = destination.1;
    let stolen = ui.begin(&mut client, &base, xid, id).await?;
    rejected(&mut stranger, &stolen, WireErrorCode::NotFound).await?;
    {
        let decoy = Window::start(target, "shift_insert", "decoy")?;
        rejected(&mut client, &stolen, WireErrorCode::Unavailable).await?;
        if ui.focused()? != decoy.1 {
            return Err("foreign focus lost".into());
        }
    }
    rejected(&mut client, &stolen, WireErrorCode::NotFound).await?;
    let dismiss = ui.begin(&mut client, &base, xid, id).await?;
    let mut cancel = base.clone();
    cancel["token"] = dismiss.token.into();
    cancel["restore"] = true.into();
    let _: OperationResult = client
        .call(Method::DesktopQuickDismiss, cancel, "OperationResult")
        .await?;
    if ui.focused()? != xid {
        return Err("dismiss failed to restore focus".into());
    }
    let selection = ui.begin(&mut client, &base, xid, id).await?;
    ui.conn
        .change_window_attributes(
            ui.root,
            &ChangeWindowAttributesAux::new().event_mask(EventMask::SUBSTRUCTURE_NOTIFY),
        )?
        .check()?;
    ui.advertise(ui.window)?;
    {
        let paste = client.call::<OperationResult>(
            Method::DesktopQuickPaste,
            &selection,
            "OperationResult",
        );
        tokio::pin!(paste);
        tokio::select! {
            early=&mut paste=>return Err(format!("paste without original target activation {early:?}").into()),
            ready=tokio::time::timeout(Duration::from_secs(2),ui.wait_activation(xid))=>ready??,
        }
        ui.advertise(0)?;
        ui.activate(xid)?;
        if tokio::time::timeout(Duration::from_millis(60), &mut paste)
            .await
            .is_ok()
        {
            return Err("paste completed without active window confirmation".into());
        }
        ui.advertise(xid)?;
        if !tokio::time::timeout(Duration::from_secs(2), &mut paste)
            .await??
            .performed
        {
            return Err("paste skipped".into());
        }
    }
    if !destination.0.wait()?.success() {
        return Err("wrong clipboard text or shortcut at target".into());
    }
    rejected(&mut client, &selection, WireErrorCode::NotFound).await?;
    eprintln!("verified EWMH transition, foreign focus refusal, exact text and one-shot tickets");
    Ok(())
}

use dzc_host::wire::ClipboardRepresentation;
use gtk::{gdk, glib, prelude::*};
use std::{cell::Cell, rc::Rc};

const MAX_READ_BYTES: usize = 16 * 1024 * 1024;

async fn request<T: 'static>(
    clipboard: &gtk::Clipboard,
    target: &gdk::Atom,
    parse: impl FnOnce(&gtk::SelectionData) -> Result<T, &'static str> + 'static,
) -> Result<T, &'static str> {
    let (send, receive) = tokio::sync::oneshot::channel();
    clipboard.request_contents(target, move |_, data| {
        let _ = send.send(parse(data));
    });
    receive
        .await
        .map_err(|_| "ClipboardForegroundUnavailable")?
}

pub(crate) async fn read(
    window: gtk::Window,
) -> Result<Vec<ClipboardRepresentation>, &'static str> {
    let clipboard =
        gtk::Clipboard::default(&window.display()).ok_or("ClipboardForegroundUnavailable")?;
    let changed = Rc::new(Cell::new(false));
    let signal = clipboard.connect_local("owner-change", false, {
        let changed = changed.clone();
        move |_| {
            changed.set(true);
            None
        }
    });
    let result = match futures_util::future::select(
        Box::pin(read_offer(&window, &clipboard, &changed)),
        glib::timeout_future(std::time::Duration::from_secs(2)),
    )
    .await
    {
        futures_util::future::Either::Left((result, _)) => result,
        futures_util::future::Either::Right(_) => Err("ClipboardForegroundUnavailable"),
    };
    clipboard.disconnect(signal);
    result
}

async fn read_offer(
    window: &gtk::Window,
    clipboard: &gtk::Clipboard,
    changed: &Cell<bool>,
) -> Result<Vec<ClipboardRepresentation>, &'static str> {
    use base64::{Engine, engine::general_purpose::STANDARD};

    let current = || !changed.get() && window.is_mapped() && window.is_active();
    if !current() {
        return Err("ClipboardForegroundUnavailable");
    }
    let offered = request(clipboard, &gdk::Atom::intern("TARGETS"), |data| {
        Ok(data.targets().unwrap_or_default())
    })
    .await?;
    if !current() {
        return Err("ClipboardForegroundUnavailable");
    }
    let formats: Vec<_> = offered
        .into_iter()
        .map(|atom| (atom.name().to_string(), atom))
        .collect();
    if formats
        .iter()
        .any(|(name, _)| name.eq_ignore_ascii_case(dzc_platform::wayland::PASSWORD_HINT_MIME))
    {
        return Err("SensitiveAccessDenied");
    }

    let lookup = |names: &[&str]| {
        names.iter().find_map(|wanted| {
            formats
                .iter()
                .find(|(name, _)| name.eq_ignore_ascii_case(wanted))
        })
    };
    let text = lookup(&["text/plain;charset=utf-8", "UTF8_STRING", "text/plain"]);
    let html = lookup(&["text/html"]);
    let uris = lookup(&["text/uri-list"]);
    let image = lookup(&[
        "image/png",
        "image/jpeg",
        "image/gif",
        "image/webp",
        "image/bmp",
    ]);
    let mut representations = Vec::new();
    let mut remaining = MAX_READ_BYTES;
    for (target, canonical) in [
        (uris, Some("text/uri-list")),
        (text, Some("text/plain")),
        (html, Some("text/html")),
        (image, None),
    ] {
        let Some((name, atom)) = target else {
            continue;
        };
        if !current() {
            return Err("ClipboardForegroundUnavailable");
        }
        let bytes = request(clipboard, atom, move |data| {
            let length =
                usize::try_from(data.length()).map_err(|_| "ClipboardForegroundUnavailable")?;
            if length > remaining {
                return Err("ClipboardForegroundTooLarge");
            }
            Ok(data.data())
        })
        .await?;
        remaining -= bytes.len();
        representations.push(ClipboardRepresentation {
            mime: canonical
                .map(str::to_owned)
                .unwrap_or_else(|| name.to_ascii_lowercase()),
            data_base64: STANDARD.encode(bytes),
        });
    }
    if !current() {
        return Err("ClipboardForegroundUnavailable");
    }
    Ok(representations)
}

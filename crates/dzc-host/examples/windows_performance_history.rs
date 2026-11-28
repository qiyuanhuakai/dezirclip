//! Read the Windows comparison's ordinary history from its original local Host.
use dzc_host::{Client, data::canonical_directory, wire::*};
use dzc_platform::ipc::Endpoint;
use std::{io, path::PathBuf, time::Duration};

fn reject(message: &'static str) -> io::Error {
    io::Error::new(io::ErrorKind::InvalidData, message)
}

#[tokio::main(flavor = "current_thread")]
async fn main() -> io::Result<()> {
    let arguments: Vec<_> = std::env::args_os().skip(1).collect();
    let [database, pid, instance] = arguments.as_slice() else {
        return Err(reject(
            "Expected the fixture database, original PID and Host instance",
        ));
    };
    let database = PathBuf::from(database);
    let pid: u32 = pid
        .to_str()
        .and_then(|value| value.parse().ok())
        .filter(|pid| *pid != 0)
        .ok_or_else(|| reject("Invalid original PID"))?;
    let instance = instance
        .to_str()
        .filter(|value| !value.is_empty())
        .ok_or_else(|| reject("Invalid original Host instance"))?;
    if !database.is_absolute() || !database.is_file() {
        return Err(reject("The original fixture profile must already exist"));
    }

    let receipt = tokio::time::timeout(Duration::from_secs(8), async {
        let directory = canonical_directory(&database).map_err(io::Error::other)?;
        let endpoint = Endpoint::for_current_session(&directory)?;
        let mut client = Client::connect(&endpoint, ClientRole::Surface, None).await?;
        if client.peer.pid() != Some(pid) || client.hello.state.service_instance_id != instance
            || client.hello.permissions != [Permission::HistoryRead]
        {
            return Err(reject("The peer is not the original read-only Host"));
        }
        let status: ServiceStatus = client.call(Method::ServiceStatus, EmptyParams {}, "ServiceStatus").await?;
        if status.mode != HostMode::Embedded || !status.capture_owner || status.privacy.active
            || status.state.service_instance_id != instance
        {
            return Err(reject("The Embedded Host lost its fixture ownership"));
        }
        let history: HistoryResult = client.call(Method::SurfaceHistoryList, HistoryPageParams {
            limit: 150, offset: 0, kind: None, tag: None, pinned: None,
        }, "HistoryResult").await?;
        Ok::<_, io::Error>(serde_json::json!({
            "peer_pid": pid, "core_version": client.hello.core_version, "status": status, "entries": history.entries,
        }))
    }).await.map_err(|_| io::Error::from(io::ErrorKind::TimedOut))??;
    serde_json::to_writer(io::stdout().lock(), &receipt)?;
    Ok(())
}

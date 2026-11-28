import Darwin
import DzcProtocol
import DzcSession
import DzcTransport
import Foundation
import Testing

private func socketPair() throws -> (Int32, Int32) {
    var descriptors: [Int32] = [0, 0]
    let status = descriptors.withUnsafeMutableBufferPointer {
        Darwin.socketpair(AF_UNIX, SOCK_STREAM, 0, $0.baseAddress)
    }
    guard status == 0 else { throw LocalFrameError.socket(errno) }
    var timeout = timeval(tv_sec: 1, tv_usec: 0)
    guard setsockopt(descriptors[1], SOL_SOCKET, SO_RCVTIMEO, &timeout, socklen_t(MemoryLayout<timeval>.size)) == 0 else {
        let error = LocalFrameError.socket(errno)
        Darwin.close(descriptors[0])
        Darwin.close(descriptors[1])
        throw error
    }
    return (descriptors[0], descriptors[1])
}

private func sockets() throws -> (LocalFrameConnection, Int32) {
    let (client, peer) = try socketPair()
    do {
        return (try LocalFrameConnection(verifiedSocket: client), peer)
    } catch {
        Darwin.close(peer)
        throw error
    }
}

private func write(_ fd: Int32, _ data: Data) throws {
    try FileHandle(fileDescriptor: fd, closeOnDealloc: false).write(contentsOf: data)
}

@Test func framedExchangeUsesNetworkByteOrderAndUtf8() async throws {
    let (stream, peer) = try sockets()
    defer { Darwin.close(peer) }
    // Split the header and payload across writes against the real socket.
    try write(peer, Data([0, 0]))
    try write(peer, Data([0, 3]))
    try write(peer, Data("中".utf8))
    let result = try await stream.exchange(Data("{}".utf8))
    #expect(result == Data("中".utf8))
    let request = try FileHandle(fileDescriptor: peer, closeOnDealloc: false).read(upToCount: 6)
    #expect(request == Data([0, 0, 0, 2, 123, 125]))
}

@Test func malformedResponseRetiresTheConnection() async throws {
    for (bytes, expected) in [
        ([UInt8(0), 16, 0, 1], LocalFrameError.invalidLength),
        ([UInt8(0), 0, 0, 0], LocalFrameError.invalidLength),
        ([UInt8(0), 0, 0, 1, 255], LocalFrameError.invalidUTF8),
    ] {
        let (stream, peer) = try sockets()
        defer { Darwin.close(peer) }
        try write(peer, Data(bytes))
        await #expect(throws: expected) { try await stream.exchange(Data("{}".utf8)) }
        await #expect(throws: LocalFrameError.disconnected) { try await stream.exchange(Data("{}".utf8)) }
    }
}

@Test func exchangeOnAnAdoptedSocketReportsPeerClosure() async throws {
    let (stream, peer) = try sockets()
    try #require(Darwin.close(peer) == 0)
    await #expect(throws: LocalFrameError.disconnected) { try await stream.exchange(Data("{}".utf8)) }
}

@Test func partialFrameUsesOneDeadline() async throws {
    let (stream, peer) = try sockets()
    defer { Darwin.close(peer) }
    try write(peer, Data([0, 0, 0, 4, 123]))
    await #expect(throws: LocalFrameError.timedOut) {
        try await stream.exchange(Data("{}".utf8), timeoutMilliseconds: 55)
    }
}

@Test func cancellingAnOutstandingExchangeDoesNotWaitForTheDeadline() async throws {
    let (stream, peer) = try sockets()
    defer { Darwin.close(peer) }
    let worker = Task.detached { try await stream.exchange(Data("{}".utf8), timeoutMilliseconds: 5_000) }
    let request = try FileHandle(fileDescriptor: peer, closeOnDealloc: false).read(upToCount: 6)
    #expect(request == Data([0, 0, 0, 2, 123, 125]))
    let clock = ContinuousClock()
    let start = clock.now
    worker.cancel()
    await #expect(throws: CancellationError.self) { try await worker.value }
    #expect(clock.now - start < .seconds(1))
    await #expect(throws: LocalFrameError.disconnected) { try await stream.exchange(Data("{}".utf8)) }
}

@Test func closingAnOutstandingExchangeWakesItsWorker() async throws {
    let (stream, peer) = try sockets()
    defer { Darwin.close(peer) }
    let exchange = Task.detached { try await stream.exchange(Data("{}".utf8), timeoutMilliseconds: 5_000) }
    defer { exchange.cancel() }
    let request = try FileHandle(fileDescriptor: peer, closeOnDealloc: false).read(upToCount: 6)
    #expect(request == Data([0, 0, 0, 2, 123, 125]))

    let start = ContinuousClock.now
    await stream.invalidate()
    #expect(ContinuousClock.now - start < .seconds(1))
    await #expect(throws: LocalFrameError.disconnected) { try await exchange.value }
    await #expect(throws: LocalFrameError.disconnected) { try await stream.exchange(Data("{}".utf8)) }
}

@Test func framingRejectsDeepJSONAndIgnoresBracketsInsideStrings() async throws {
    let (stream, peer) = try sockets()
    defer { Darwin.close(peer) }

    let depth = WireLimits.maximumJSONDepth + 1
    let nested = Data((String(repeating: "[", count: depth) + "0" + String(repeating: "]", count: depth)).utf8)
    await #expect(throws: LocalFrameError.nestingLimit) { try await stream.exchange(nested) }

    let quoted = Data(("\"" + String(repeating: #"\"[{"#, count: depth) + "\"").utf8)
    var length = UInt32(quoted.count).bigEndian
    try write(peer, Data(bytes: &length, count: 4) + quoted)
    let result = try await stream.exchange(Data("{}".utf8))
    #expect(result == quoted)

    length = UInt32(nested.count).bigEndian
    try write(peer, Data(bytes: &length, count: 4) + nested)
    await #expect(throws: LocalFrameError.nestingLimit) { try await stream.exchange(Data("{}".utf8)) }
    await #expect(throws: LocalFrameError.disconnected) { try await stream.exchange(Data("{}".utf8)) }
}

private func hostState() -> [String: Any] {
    ["service_instance_id": "fixture", "history_revision": 4, "privacy_epoch": 2, "event_sequence": 7]
}

private func reply(_ peer: Int32, _ message: [String: Any]) throws {
    let body = try JSONSerialization.data(withJSONObject: message)
    var length = UInt32(body.count).bigEndian
    try write(peer, Data(bytes: &length, count: 4) + body)
}

private func respond(_ peer: Int32, id: String, result: [String: Any]) throws {
    try reply(peer, ["request_id": id, "result": result])
}

private func requestMethod(_ peer: Int32) throws -> String {
    let file = FileHandle(fileDescriptor: peer, closeOnDealloc: false)
    func readExactly(_ length: Int) throws -> Data {
        var bytes = Data()
        while bytes.count < length {
            guard let next = try file.read(upToCount: length - bytes.count), !next.isEmpty else {
                throw LocalFrameError.disconnected
            }
            bytes.append(next)
        }
        return bytes
    }

    let length = try readExactly(4).reduce(0) { ($0 << 8) | Int($1) }
    guard length > 0, length <= WireLimits.maximumFrameBytes else { throw LocalFrameError.invalidLength }
    let request = try JSONSerialization.jsonObject(with: readExactly(length)) as? [String: Any]
    return try #require(request?["method"] as? String)
}

private func hello(_ peer: Int32, permissions: [String] = ["history_read", "desktop_history", "clipboard_copy"],
                   coreVersion: String = "0.2.0") throws {
    try respond(peer, id: "1", result: [
        "session_id": "test-session", "protocol_version": ["major": 1, "minor": 0], "core_version": coreVersion,
        "permissions": permissions, "state": hostState(), "max_frame_bytes": WireLimits.maximumFrameBytes,
    ])
}

private func openDesktop(_ socket: Int32, expectedInstance: String = "fixture") async throws -> DesktopSession {
    try await DesktopSession.open(verifiedSocket: socket, expectedInstance: expectedInstance,
                                  grant: String(repeating: "a", count: 64), clientVersion: "0.2.0", requireCopy: true)
}

@Test func desktopSessionRejectsAnOlderHostWithTheSameWireVersion() async throws {
    let (socket, peer) = try socketPair()
    defer { Darwin.close(peer) }
    try hello(peer, coreVersion: "0.1.0")
    await #expect(throws: DesktopSessionError.incompatibleHost) { try await openDesktop(socket) }
}

@Test func desktopSessionRejectsWrongInstanceAndMissingPermissions() async throws {
    for (instance, permissions, error) in [
        ("replacement", ["history_read", "desktop_history", "clipboard_copy"], DesktopSessionError.wrongInstance),
        ("fixture", ["history_read"], DesktopSessionError.missingPermission(.desktopHistory)),
    ] {
        let (socket, peer) = try socketPair()
        defer { Darwin.close(peer) }
        try hello(peer, permissions: permissions)
        await #expect(throws: error) { try await openDesktop(socket, expectedInstance: instance) }
    }
}

@Test func desktopSessionRejectsAReplyWithWrongCorrelation() async throws {
    let (socket, peer) = try socketPair()
    defer { Darwin.close(peer) }
    try hello(peer)
    try respond(peer, id: "previous", result: ["events": [], "state": hostState(), "resync_required": true])
    let session = try await openDesktop(socket)
    await #expect(throws: DesktopSessionError.invalidResponse) { try await session.subscribe(after: session.hello.state) }
    await #expect(throws: DesktopSessionError.disconnected) { try await session.subscribe(after: session.hello.state) }
}

@Test func privacyMutationRequiresPermissionAndLostReplyIsAmbiguous() async throws {
    let (readSocket, readPeer) = try socketPair()
    defer { Darwin.close(readPeer) }
    try hello(readPeer)
    let read = try await openDesktop(readSocket)
    let enable = try PrivacySetParams(active: true)
    await #expect(throws: DesktopSessionError.missingPermission(.privacyWrite)) { try await read.setPrivacy(enable) }
    try respond(readPeer, id: "2", result: ["active": false, "privacy_epoch": 2, "expires_at_ms": NSNull()])
    let unchanged = try await read.privacyState()
    #expect(!unchanged.active && unchanged.privacyEpoch == 2 && unchanged.expiresAtMs == nil)
    let encoded = try JSONEncoder().encode(unchanged)
    let fields = try #require(try JSONSerialization.jsonObject(with: encoded) as? [String: Any])
    #expect(fields["expires_at_ms"] is NSNull)
    #expect(throws: DecodingError.self) {
        try JSONDecoder().decode(PrivacyState.self, from: Data(#"{"active":false,"privacy_epoch":2}"#.utf8))
    }
    await read.close()

    let (writeSocket, writePeer) = try socketPair()
    defer { Darwin.close(writePeer) }
    try hello(writePeer, permissions: ["history_read", "desktop_history", "clipboard_copy", "privacy_write"])
    let write = try await openDesktop(writeSocket)
    #expect(Darwin.shutdown(writePeer, SHUT_WR) == 0)
    await #expect(throws: DesktopSessionError.privacyOutcomeUnknown) { try await write.setPrivacy(enable) }
    await #expect(throws: DesktopSessionError.disconnected) { try await write.privacyState() }
}

@Test func desktopSessionReturnsResyncAndRejectsInvalidSnapshotChunks() async throws {
    let (socket, peer) = try socketPair()
    defer { Darwin.close(peer) }
    try hello(peer)
    try respond(peer, id: "2", result: ["events": [], "state": hostState(), "resync_required": true])
    try respond(peer, id: "3", result: [
        "snapshot_id": String(repeating: "1", count: 32), "total_bytes": 2, "state": hostState(),
    ])
    try respond(peer, id: "4", result: [
        "data_base64": "e30=", "offset": 0, "next_offset": 1, "finished": true, "state": hostState(),
    ])
    let session = try await openDesktop(socket)
    let stale = try RuntimeState(serviceInstanceId: "retired-fixture", historyRevision: 4, privacyEpoch: 2, eventSequence: 7)
    await #expect(throws: DesktopSessionError.wrongInstance) { try await session.subscribe(after: stale) }
    let events = try await session.subscribe(after: session.hello.state)
    #expect(events.resyncRequired)
    let page = try DesktopPageParams(limit: 20, offset: 0)
    await #expect(throws: DesktopSessionError.invalidSnapshot) { try await session.historyPage(page) }
    await #expect(throws: DesktopSessionError.disconnected) { try await session.historyPage(page) }
}

@Test func expiredSnapshotCanBeReplacedWithAFreshPage() async throws {
    let (socket, peer) = try socketPair()
    defer { Darwin.close(peer) }
    try hello(peer)
    try respond(peer, id: "2", result: [
        "snapshot_id": String(repeating: "1", count: 32), "total_bytes": 2, "state": hostState(),
    ])
    try reply(peer, ["request_id": "3", "error": ["code": "not_found", "message": "snapshot expired"]])
    let body = #"{"entries":[]}"#
    try respond(peer, id: "4", result: [
        "snapshot_id": String(repeating: "0", count: 32), "total_bytes": body.utf8.count,
        "inline_json": body, "state": hostState(),
    ])
    let session = try await openDesktop(socket)
    let page = try DesktopPageParams(limit: 20, offset: 0)
    await #expect(throws: DesktopSessionError.remote(.notFound)) { try await session.historyPage(page) }
    let result = try await session.historyPage(page)
    #expect(result.value.entries.isEmpty)
    #expect(result.state == session.hello.state)
    #expect(try requestMethod(peer) == "hello")
    #expect(try requestMethod(peer) == "desktop.history.page")
    #expect(try requestMethod(peer) == "desktop.snapshot.read")
    #expect(try requestMethod(peer) == "desktop.history.page")
    await session.close()
}

@Test func cancellingChunkedHistoryKeepsTheCopyConnectionUsable() async throws {
    let (querySocket, queryPeer) = try socketPair()
    defer { Darwin.close(queryPeer) }
    try hello(queryPeer)
    try respond(queryPeer, id: "2", result: [
        "snapshot_id": String(repeating: "1", count: 32), "total_bytes": 20, "state": hostState(),
    ])
    let query = try await openDesktop(querySocket)

    let (copySocket, copyPeer) = try socketPair()
    defer { Darwin.close(copyPeer) }
    try hello(copyPeer)
    let actions = try await openDesktop(copySocket)

    let page = try DesktopPageParams(limit: 20, offset: 0)
    let loading = Task.detached { try await query.historyPage(page) }
    defer { loading.cancel() }
    #expect(try requestMethod(queryPeer) == "hello")
    #expect(try requestMethod(queryPeer) == "desktop.history.page")
    try #require(try requestMethod(queryPeer) == "desktop.snapshot.read")

    try respond(copyPeer, id: "2", result: ["performed": true])
    let first = try await actions.copy(id: 1, state: actions.hello.state)
    #expect(first.performed)

    loading.cancel()
    await #expect(throws: CancellationError.self) { try await loading.value }
    await #expect(throws: DesktopSessionError.disconnected) { try await query.historyPage(page) }
    try respond(copyPeer, id: "3", result: ["performed": true])
    let second = try await actions.copy(id: 2, state: actions.hello.state)
    #expect(second.performed)
    await actions.close()
}

@Test func desktopSessionReportsAnAmbiguousCopyAndDoesNotReuseTheStream() async throws {
    let (socket, peer) = try socketPair()
    defer { Darwin.close(peer) }
    try hello(peer)
    #expect(Darwin.shutdown(peer, SHUT_WR) == 0)
    let session = try await openDesktop(socket)
    let state = session.hello.state
    await #expect(throws: DesktopSessionError.copyOutcomeUnknown) { try await session.copy(id: 1, state: state) }
    await #expect(throws: DesktopSessionError.disconnected) { try await session.copy(id: 1, state: state) }
}

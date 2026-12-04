import DzcProtocol
import DzcTransport
import Foundation
import Testing

private func roundTrip<T: Codable>(_ type: T.Type, bytes: Data) throws -> Data {
    try LocalFrameConnection.validateJSONPayload(bytes)
    return try JSONEncoder().encode(JSONDecoder().decode(type, from: bytes))
}

@Test func sharedWireFixturesMatchRustAndGo() throws {
    let fixtureURL = URL(
        fileURLWithPath: "../../../../protocol/fixtures/messages.json",
        relativeTo: URL(fileURLWithPath: #filePath).deletingLastPathComponent()
    ).standardizedFileURL
    let fixtureData = try Data(contentsOf: fixtureURL)
    let fixtures = try #require(JSONSerialization.jsonObject(with: fixtureData) as? [[String: Any]])
    let codecs: [String: (Data) throws -> Data] = [
        "RuntimeState": { try roundTrip(RuntimeState.self, bytes: $0) },
        "HelloParams": { try roundTrip(HelloParams.self, bytes: $0) },
        "WireError": { try roundTrip(WireError.self, bytes: $0) },
        "Event": { try roundTrip(Event.self, bytes: $0) },
        "EventData": { try roundTrip(EventData.self, bytes: $0) },
        "PrivacyState": { try roundTrip(PrivacyState.self, bytes: $0) },
        "PrivacySetParams": { try roundTrip(PrivacySetParams.self, bytes: $0) },
        "DesktopProfileInfo": { try roundTrip(DesktopProfileInfo.self, bytes: $0) },
        "SourceAppIcon": { try roundTrip(SourceAppIcon.self, bytes: $0) },
        "SurfacePasteResult": { try roundTrip(SurfacePasteResult.self, bytes: $0) },
    ]
    var exercised = Set<String>()
    for fixture in fixtures {
        let schema = try #require(fixture["schema"] as? String)
        guard let codec = codecs[schema] else { continue }
        let name = try #require(fixture["name"] as? String)
        let valid = try #require((fixture["typed_valid"] ?? fixture["valid"]) as? Bool)
        let value = try #require(fixture["value"])
        let data = try JSONSerialization.data(withJSONObject: value)
        exercised.insert(schema)
        if valid {
            let output = try JSONSerialization.jsonObject(with: codec(data))
            let expected = fixture["expected"] ?? value
            let actualData = try JSONSerialization.data(withJSONObject: output, options: [.sortedKeys])
            let expectedData = try JSONSerialization.data(withJSONObject: expected, options: [.sortedKeys])
            #expect(actualData == expectedData, "\(name)")
        } else {
            #expect(throws: (any Error).self, "\(name)") { try codec(data) }
        }
    }
    #expect(exercised == Set(codecs.keys))
}

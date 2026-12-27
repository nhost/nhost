#if canImport(Darwin)
import Foundation
import XCTest
@testable import Nhost

final class BoundedURLSessionTransportTests: XCTestCase {
    private func transport(discardErrors: Bool = false) -> BoundedURLSessionTransport {
        BoundedURLSessionTransport(
            maximumResponseBytes: 4, allowedMIMETypes: ["image/png"],
            discardErrorBodies: discardErrors, requestTimeout: 17, resourceTimeout: 47,
            protocolClasses: [BoundedResponseProtocol.self]
        )
    }

    private func request(_ path: String) throws -> NhostRequest {
        try NhostRequest(
            method: "GET", url: XCTUnwrap(URL(string: "https://fixture.invalid/\(path)")),
            headers: ["Authorization": "Bearer fixture", "Cache-Control": "public"]
        )
    }

    func testBoundedTransportUsesPrivateSessionAndPreservesHeaders() async throws {
        let client = transport()
        let configuration = client.sessionConfiguration
        XCTAssertNil(configuration.urlCache)
        XCTAssertNil(configuration.httpCookieStorage)
        XCTAssertNil(configuration.urlCredentialStorage)
        XCTAssertFalse(configuration.httpShouldSetCookies)
        XCTAssertEqual(configuration.timeoutIntervalForResource, 47)
        let result = try await client.fetch(request("exact"))
        XCTAssertEqual(result.status, 200)
        XCTAssertEqual(result.header(named: "ETag"), "fixture")
        XCTAssertEqual(result.body, Data([1, 2, 3, 4]))
    }

    func testRejectsOversizeDeclarationsStreamOverflowsWrongTypeAndUnexpectedURL() async throws {
        for path in ["declared", "chunked", "wrong-type", "wrong-url", "oversize-error"] {
            do {
                _ = try await transport().fetch(request(path))
                XCTFail("Accepted \(path)")
            } catch FetchError.invalidResponse {}
        }
    }

    func testDeclinesRedirectAndPreservesStatusWithoutReadingDiscardedBodies() async throws {
        for (path, status) in [("redirect", 307), ("not-modified", 304), ("oversize-error", 403)] {
            let result = try await transport(discardErrors: true).fetch(request(path))
            XCTAssertEqual(result.status, status)
            XCTAssertTrue(result.body.isEmpty)
        }
        let error = try await transport().fetch(request("error"))
        XCTAssertEqual(error.status, 400)
        XCTAssertEqual(error.body, Data([1, 2, 3, 4]))
    }

    func testRejectsInsecureURLsAndFileBodiesBeforeDispatch() async throws {
        for request in [
            NhostRequest(method: "GET", url: try XCTUnwrap(URL(string: "http://fixture.invalid/plain"))),
            NhostRequest(method: "POST", url: try request("file").url, bodyFileURL: URL(fileURLWithPath: "/unused")),
        ] {
            do {
                _ = try await transport().fetch(request)
                XCTFail("Unexpected dispatch")
            } catch FetchError.encoding {}
        }
    }
}

private final class BoundedResponseProtocol: URLProtocol, @unchecked Sendable {
    override class func canInit(with request: URLRequest) -> Bool { request.url?.host == "fixture.invalid" }
    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }
    override func stopLoading() {}

    override func startLoading() {
        guard let url = request.url else { return XCTFail("No URL") }
        XCTAssertEqual(request.value(forHTTPHeaderField: "Cache-Control"), "no-store")
        XCTAssertEqual(request.cachePolicy, .reloadIgnoringLocalCacheData)
        XCTAssertEqual(request.timeoutInterval, 17)
        XCTAssertEqual(request.value(forHTTPHeaderField: "Authorization"), "Bearer fixture")
        var headers = ["Content-Type": "image/png", "ETag": "fixture"]
        let destination = url.appendingPathComponent("unexpected")
        let path = url.lastPathComponent
        var status = 200
        switch path {
        case "declared": headers["Content-Length"] = "5"
        case "wrong-type": headers["Content-Type"] = "text/plain"
        case "redirect":
            status = 307
            headers["Location"] = destination.absoluteString
        case "not-modified":
            status = 304
            headers["Content-Length"] = "1000"
        case "error", "oversize-error":
            status = path == "error" ? 400 : 403
            headers["Content-Type"] = "application/json"
        case "exact", "chunked", "wrong-url": break
        default: XCTFail("Unexpected request")
        }
        guard let response = HTTPURLResponse(
            url: path == "wrong-url" ? destination : url,
            statusCode: status, httpVersion: nil, headerFields: headers
        ) else { return XCTFail("Missing response") }
        if status == 307 {
            client?.urlProtocol(self, wasRedirectedTo: URLRequest(url: destination), redirectResponse: response)
            // A declined redirect returns the original HTTP response. The
            // protocol still owns delivery of that response and its body.
        }
        client?.urlProtocol(self, didReceive: response, cacheStoragePolicy: .allowed)
        if status != 304 {
            client?.urlProtocol(self, didLoad: Data([1, 2, 3, 4]))
            if path == "chunked" || path == "oversize-error" {
                client?.urlProtocol(self, didLoad: Data([5]))
            }
        }
        client?.urlProtocolDidFinishLoading(self)
    }
}
#endif

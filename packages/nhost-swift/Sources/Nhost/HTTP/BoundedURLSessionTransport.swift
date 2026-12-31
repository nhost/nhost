#if canImport(Darwin)
import Foundation

private final class RejectRedirects: NSObject, URLSessionTaskDelegate {
    func urlSession(
        _ session: URLSession,
        task: URLSessionTask,
        willPerformHTTPRedirection response: HTTPURLResponse,
        newRequest request: URLRequest,
        completionHandler: @escaping @Sendable (URLRequest?) -> Void
    ) {
        completionHandler(nil)
    }
}

/// A no-store HTTPS transport for bounded, in-memory requests on Apple platforms.
/// Rejects redirects, file-backed request bodies, and oversized responses.
/// This does not disable a separate GraphQL response cache on a client.
public final class BoundedURLSessionTransport: HTTPTransport {
    private let session: URLSession
    private let maximumResponseBytes: Int
    private let allowedMIMETypes: Set<String>?
    private let discardErrorBodies: Bool
    private let requestTimeout: TimeInterval

    /// A MIME allowlist applies only to successful responses with a body.
    /// Discarding non-2xx bodies preserves their status and headers but prevents
    /// decoding structured service errors. Leave it off for Auth refresh.
    public init(
        maximumResponseBytes: Int,
        allowedMIMETypes: Set<String>? = nil,
        discardErrorBodies: Bool = false,
        requestTimeout: TimeInterval = 60,
        resourceTimeout: TimeInterval = 300,
        protocolClasses: [AnyClass]? = nil
    ) {
        self.maximumResponseBytes = maximumResponseBytes
        self.allowedMIMETypes = allowedMIMETypes.map { Set($0.map { $0.lowercased() }) }
        self.discardErrorBodies = discardErrorBodies
        self.requestTimeout = requestTimeout
        let configuration = URLSessionConfiguration.ephemeral
        configuration.urlCache = nil
        configuration.httpCookieStorage = nil
        configuration.urlCredentialStorage = nil
        configuration.httpShouldSetCookies = false
        configuration.requestCachePolicy = .reloadIgnoringLocalCacheData
        configuration.timeoutIntervalForResource = resourceTimeout
        if let protocolClasses { configuration.protocolClasses = protocolClasses }
        session = URLSession(configuration: configuration, delegate: RejectRedirects(), delegateQueue: nil)
    }

    deinit { session.invalidateAndCancel() }

    var sessionConfiguration: URLSessionConfiguration { session.configuration }

    public func fetch(_ request: NhostRequest) async throws -> NhostRawResponse {
        try Task.checkCancellation()
        guard request.url.scheme?.lowercased() == "https", request.url.host != nil,
              request.url.user == nil, request.url.password == nil, request.bodyFileURL == nil,
              maximumResponseBytes >= 0 else {
            throw FetchError.encoding("Expected HTTPS, an in-memory body and a nonnegative response limit")
        }
        try NhostHeaderLookup.validateValues(in: request.headers)
        var outgoing = URLSessionTransport.urlRequest(from: request)
        outgoing.httpBody = request.body
        outgoing.cachePolicy = .reloadIgnoringLocalCacheData
        outgoing.setValue("no-store", forHTTPHeaderField: "Cache-Control")
        outgoing.timeoutInterval = requestTimeout
        do {
            let (stream, response) = try await session.bytes(for: outgoing)
            defer { stream.task.cancel() }
            try Task.checkCancellation()
            guard let http = response as? HTTPURLResponse, http.url == request.url else {
                throw FetchError.invalidResponse("Unexpected HTTP response or URL")
            }
            let status = http.statusCode
            let headers = URLSessionTransport.headers(from: http)
            let success = (200..<300).contains(status)
            if request.method == "HEAD" || status == 204 || status == 304 || (!success && discardErrorBodies) {
                return NhostRawResponse(status: status, headers: headers)
            }
            if success, let allowedMIMETypes,
               !allowedMIMETypes.contains(http.mimeType?.lowercased() ?? "") {
                throw FetchError.invalidResponse("Unexpected response MIME type")
            }
            let tooLarge = FetchError.invalidResponse("Response exceeds byte limit")
            guard http.expectedContentLength <= Int64(maximumResponseBytes) else { throw tooLarge }
            var body = Data()
            for try await byte in stream {
                guard body.count < maximumResponseBytes else { throw tooLarge }
                body.append(byte)
            }
            try Task.checkCancellation()
            return NhostRawResponse(status: status, headers: headers, body: body)
        } catch {
            throw URLSessionTransport.failure(error)
        }
    }
}
#endif

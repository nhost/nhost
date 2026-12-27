import Foundation

/// Common surface of every error the Nhost service clients throw
/// (`FetchError` from Auth/Storage, `GraphQLExecutionError` from GraphQL,
/// `FunctionsHTTPError` from Functions), so a single `catch let error as
/// NhostServiceError` can handle a mixed workflow generically — the
/// counterpart of nhost-js's single `FetchError<T>` class.
public protocol NhostServiceError: Error, Sendable {
    /// HTTP status code of the failing response, when one was received.
    var statusCode: Int? { get }
    /// Headers of the failing response, empty when no response was received.
    var responseHeaders: [String: String] { get }
    /// Human-readable error messages extracted from the response or failure.
    var messages: [String] { get }
}

public struct NhostHTTPError: Error, Sendable, Equatable {
    /// Distinguishes a failed managed refresh from the request that needed it.
    public enum Origin: Sendable, Equatable {
        case request
        case sessionRefresh
    }

    public internal(set) var origin: Origin = .request
    public let status: Int
    public let headers: [String: String]
    public let body: JSONValue?
    public let rawBody: Data
    public let messages: [String]

    public init(
        status: Int,
        headers: [String: String],
        body: JSONValue?,
        rawBody: Data,
        messages: [String]
    ) {
        self.status = status
        self.headers = headers
        self.body = body
        self.rawBody = rawBody
        self.messages = messages
    }

    public static func decode(status: Int, headers: [String: String], body rawBody: Data) -> NhostHTTPError {
        let decodedBody = try? NhostJSON.restDecoder.decode(JSONValue.self, from: rawBody)
        let messages = NhostErrorMessageExtractor.messages(from: decodedBody, status: status)

        return NhostHTTPError(
            status: status,
            headers: headers,
            body: decodedBody,
            rawBody: rawBody,
            messages: messages
        )
    }

    /// Decodes the raw error body into a typed error model, mirroring nhost-js's
    /// `FetchError<ErrorResponse>.body` pattern:
    ///
    /// ```swift
    /// catch let FetchError.http(error) {
    ///     let details = error.decodedBody(AuthErrorResponse.self)
    /// }
    /// ```
    public func decodedBody<Body: Decodable>(
        _ bodyType: Body.Type = Body.self,
        decoder: JSONDecoder = NhostJSON.restDecoder
    ) -> Body? {
        try? decoder.decode(bodyType, from: rawBody)
    }
}

extension NhostHTTPError: NhostServiceError {
    public var statusCode: Int? { status }
    public var responseHeaders: [String: String] { headers }
}

public enum FetchError: Error, Sendable, Equatable {
    /// URLSession supplies a typed code. Custom transports can omit it.
    case transport(String, urlErrorCode: URLError.Code?)
    case invalidResponse(String)
    case encoding(String)
    case decoding(String)
    case http(NhostHTTPError)

    /// Retain the single-argument constructor, including references such as
    /// `let makeError: (String) -> FetchError = FetchError.transport`.
    public static func transport(_ message: String) -> Self {
        .transport(message, urlErrorCode: nil)
    }

    public var status: Int? {
        guard case let .http(error) = self else { return nil }
        return error.status
    }

    public var headers: [String: String] {
        guard case let .http(error) = self else { return [:] }
        return error.headers
    }

    public var body: JSONValue? {
        guard case let .http(error) = self else { return nil }
        return error.body
    }

    public var messages: [String] {
        switch self {
        case let .transport(message, _), let .invalidResponse(message), let .encoding(message), let .decoding(message):
            [message]
        case let .http(error):
            error.messages
        }
    }
}

extension FetchError {
    /// Decodes the HTTP error body into a typed error model; `nil` for
    /// non-HTTP failures or bodies that do not match `Body`.
    public func decodedBody<Body: Decodable>(
        _ bodyType: Body.Type = Body.self,
        decoder: JSONDecoder = NhostJSON.restDecoder
    ) -> Body? {
        guard case let .http(error) = self else { return nil }
        return error.decodedBody(bodyType, decoder: decoder)
    }
}

extension FetchError: NhostServiceError {
    public var statusCode: Int? { status }
    public var responseHeaders: [String: String] { headers }
}

extension FetchError: LocalizedError {
    public var errorDescription: String? {
        messages.joined(separator: ", ")
    }
}

enum NhostErrorMessageExtractor {
    static func messages(from body: JSONValue?, status: Int) -> [String] {
        var messages: [String] = []

        if let body {
            collectMessages(from: body, into: &messages)
        }

        if messages.isEmpty {
            messages.append("HTTP request failed with status \(status)")
        }

        return messages
    }

    private static func collectMessages(from value: JSONValue, into messages: inout [String]) {
        switch value {
        case let .string(message):
            append(message, into: &messages)
        case let .array(values):
            values.forEach { collectMessages(from: $0, into: &messages) }
        case let .object(object):
            collectCommonMessageFields(from: object, into: &messages)
        case .null, .bool, .integer, .number:
            return
        }
    }

    private static func collectCommonMessageFields(
        from object: [String: JSONValue],
        into messages: inout [String]
    ) {
        ["message", "error", "description"].forEach { key in
            guard let value = object[key] else { return }
            collectMessages(from: value, into: &messages)
        }

        ["errors", "details"].forEach { key in
            guard let value = object[key] else { return }
            collectMessages(from: value, into: &messages)
        }
    }

    private static func append(_ message: String, into messages: inout [String]) {
        guard !message.isEmpty, !messages.contains(message) else { return }
        messages.append(message)
    }
}

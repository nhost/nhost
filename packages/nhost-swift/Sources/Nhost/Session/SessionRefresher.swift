import Foundation

typealias SessionRefreshSleeper = @Sendable (TimeInterval) async throws -> Void

/// The caller can stop waiting without releasing the transaction's lease.
/// Cancellation still removes queued lock acquisitions and stops retries.
/// Only an issued rotation and its commit run independently of cancellation.
func awaitRefreshTransaction<Value: Sendable>(
    _ operation: @escaping @Sendable () async throws -> Value
) async throws -> Value {
    try Task.checkCancellation()
    let results = AsyncThrowingStream<Value, Error> { continuation in
        let transaction = Task {
            do {
                continuation.yield(try await operation())
                continuation.finish()
            } catch {
                continuation.finish(throwing: error)
            }
        }
        continuation.onTermination = { reason in
            if case .cancelled = reason { transaction.cancel() }
        }
    }
    var iterator = results.makeAsyncIterator()
    guard let result = try await iterator.next() else { throw CancellationError() }
    try Task.checkCancellation()
    return result
}

/// Coordinates refresh-token rotation with the session store transaction.
public actor SessionRefresher {
    private let auth: AuthClient
    private let store: SessionStore
    private let now: @Sendable () -> Date
    private let sleeper: SessionRefreshSleeper

    public init(
        auth: AuthClient,
        store: SessionStore,
        now: @escaping @Sendable () -> Date = { Date() }
    ) {
        self.auth = auth
        self.store = store
        self.now = now
        sleeper = SessionRefreshPolicy.defaultSleep
    }

    init(
        auth: AuthClient,
        store: SessionStore,
        now: @escaping @Sendable () -> Date,
        sleeper: @escaping SessionRefreshSleeper
    ) {
        self.auth = auth
        self.store = store
        self.now = now
        self.sleeper = sleeper
    }

    /// Refreshes the current session when it is expired, lacks expiration data,
    /// is within `marginSeconds`, or when the margin is zero (forced refresh).
    ///
    /// `nil` means that storage contains no session. Coordination, storage,
    /// cancellation, non-transient Auth, and expired-session refresh failures
    /// throw. After its single retry budget is exhausted, a transient refresh
    /// failure may return the current session only while its access token is
    /// still unexpired.
    public func refreshSession(marginSeconds: Int = 60) async throws -> StoredSession? {
        try Task.checkCancellation()
        let current = try await store.get()
        try Task.checkCancellation()
        let assessment = Self.assess(
            session: current,
            marginSeconds: marginSeconds,
            now: now
        )

        guard assessment.needsRefresh else {
            return assessment.session
        }

        let environment = SessionRefreshEnvironment(
            auth: auth,
            marginSeconds: marginSeconds,
            now: now,
            sleeper: sleeper,
            retryBudget: SessionRefreshRetryBudget()
        )

        let original = current.map(SessionRefreshTokenIdentity.init)
        return try await awaitRefreshTransaction { [store] in
            try await store.withTransaction { context in
                try await self.refreshSession(in: context, environment: environment, original: original)
            }
        }
    }

    /// Reassesses and, when necessary, refreshes using an already-held session
    /// transaction. Managed Auth mutations use this path so refresh,
    /// Authorization preparation, network work, and outcome mutation acquire
    /// coordination exactly once.
    func refreshSession(
        in context: SessionTransactionContext,
        marginSeconds: Int
    ) async throws -> StoredSession? {
        let environment = SessionRefreshEnvironment(
            auth: auth,
            marginSeconds: marginSeconds,
            now: now,
            sleeper: sleeper,
            retryBudget: SessionRefreshRetryBudget()
        )
        return try await refreshSession(in: context, environment: environment)
    }

    /// Applies the shared post-rotation persistence discipline while the caller
    /// holds the transaction that authorized use of `consumedIdentity`.
    static func persistAfterRotation(
        _ response: AuthSession,
        consumedIdentity: SessionRefreshTokenIdentity,
        context: SessionTransactionContext
    ) async throws -> StoredSession {
        let rotated: StoredSession
        do {
            rotated = try StoredSession(response)
        } catch {
            try await throwPersistenceAfterRotation(
                consumedIdentity: consumedIdentity,
                context: context
            )
        }
        return try await persistAfterRotation(
            rotated,
            consumedIdentity: consumedIdentity,
            context: context
        )
    }

    /// Clears only the exact consumed token, then reports unprovable persistence.
    static func throwPersistenceAfterRotation(
        consumedIdentity: SessionRefreshTokenIdentity,
        context: SessionTransactionContext
    ) async throws -> Never {
        do {
            _ = try await context.remove(ifRefreshTokenMatches: consumedIdentity)
        } catch {
            throw SessionRefreshError.persistenceAfterRotation
        }
        throw SessionRefreshError.persistenceAfterRotation
    }

    private func refreshSession(
        in context: SessionTransactionContext,
        environment: SessionRefreshEnvironment,
        original: SessionRefreshTokenIdentity? = nil
    ) async throws -> StoredSession? {
        let lockedSession = try await context.get()
        let lockedAssessment = Self.assess(
            session: lockedSession,
            marginSeconds: environment.marginSeconds,
            now: environment.now
        )

        guard let session = lockedAssessment.session else {
            return nil
        }
        guard lockedAssessment.needsRefresh else {
            return session
        }
        // Another coordinated refresh may already have rotated the credential
        // we wanted to force. A later, non-overlapping force still rotates.
        if environment.marginSeconds == 0, let original,
           original != SessionRefreshTokenIdentity(session), !lockedAssessment.sessionExpired {
            return session
        }

        return try await Self.refresh(
            session: session,
            assessment: lockedAssessment,
            context: context,
            environment: environment,
            mayRefreshReplacement: true
        )
    }
}

private extension SessionRefresher {
    static func refresh(
        session: StoredSession,
        assessment: SessionRefreshAssessment,
        context: SessionTransactionContext,
        environment: SessionRefreshEnvironment,
        mayRefreshReplacement: Bool
    ) async throws -> StoredSession? {
        let consumedIdentity = SessionRefreshTokenIdentity(session)
        let persisted: StoredSession

        do {
            persisted = try await requestRefresh(
                identity: consumedIdentity,
                context: context,
                environment: environment
            )
        } catch {
            if SessionRefreshPolicy.isCancellation(error) || Task.isCancelled {
                throw CancellationError()
            }

            if SessionRefreshPolicy.isInvalidRefreshToken(error) {
                return try await handleInvalidRefreshToken(
                    error: error,
                    rejectedIdentity: consumedIdentity,
                    context: context,
                    environment: environment,
                    mayRefreshReplacement: mayRefreshReplacement
                )
            }

            if SessionRefreshPolicy.isTransient(error), !assessment.sessionExpired {
                return session
            }
            throw error
        }

        try Task.checkCancellation()
        return persisted
    }

    private static func requestRefresh(
        identity: SessionRefreshTokenIdentity,
        context: SessionTransactionContext,
        environment: SessionRefreshEnvironment
    ) async throws -> StoredSession {
        while true {
            try Task.checkCancellation()
            do {
                // The coordination owner awaits this task even if its own waiter
                // cancels. Do not lose a successful rotation to URLSession cancellation.
                return try await Task {
                    let response = try await environment.auth.refreshToken(
                        body: AuthRefreshTokenRequest(refreshToken: identity.token)
                    ).body
                    return try await persistAfterRotation(response, consumedIdentity: identity, context: context)
                }.value
            } catch {
                if SessionRefreshPolicy.isCancellation(error) || Task.isCancelled {
                    throw CancellationError()
                }

                guard let delay = SessionRefreshPolicy.retryDelay(for: error, now: environment.now),
                      environment.retryBudget.consume()
                else {
                    // Only mark the Auth exchange, not storage, sleep, or the downstream request.
                    // Keep the HTTP payload intact for conditional invalid-token handling.
                    if case FetchError.http(var response) = error {
                        response.origin = .sessionRefresh
                        throw FetchError.http(response)
                    }
                    throw error
                }

                if delay > 0 {
                    try await environment.sleeper(delay)
                }
            }
        }
    }

    private static func handleInvalidRefreshToken(
        error: any Error,
        rejectedIdentity: SessionRefreshTokenIdentity,
        context: SessionTransactionContext,
        environment: SessionRefreshEnvironment,
        mayRefreshReplacement: Bool
    ) async throws -> StoredSession? {
        while true {
            guard let current = try await context.get() else {
                return nil
            }

            if SessionRefreshTokenIdentity(current) == rejectedIdentity {
                if try await context.remove(ifRefreshTokenMatches: rejectedIdentity) {
                    throw error
                }
                // Storage changed between the read and conditional remove.
                // Re-read and assess the replacement without leaving ownership.
                continue
            }

            let replacementAssessment = assess(
                session: current,
                marginSeconds: environment.marginSeconds,
                now: environment.now
            )
            guard replacementAssessment.needsRefresh else {
                return current
            }

            guard mayRefreshReplacement else {
                if !replacementAssessment.sessionExpired {
                    return current
                }
                throw error
            }

            return try await refresh(
                session: current,
                assessment: replacementAssessment,
                context: context,
                environment: environment,
                mayRefreshReplacement: false
            )
        }
    }

    private static func persistAfterRotation(
        _ rotated: StoredSession,
        consumedIdentity: SessionRefreshTokenIdentity,
        context: SessionTransactionContext
    ) async throws -> StoredSession {
        if await attemptConditionalPersist(rotated, consumedIdentity: consumedIdentity, context: context) {
            return rotated
        }

        let firstRead = try await readableSession(context)
        if let firstRead {
            if provesPersistence(firstRead, of: rotated) {
                return firstRead
            }
            guard SessionRefreshTokenIdentity(firstRead) == consumedIdentity else {
                // Another writer installed a replacement; never overwrite it.
                throw SessionRefreshError.persistenceAfterRotation
            }
        }

        if await attemptConditionalPersist(rotated, consumedIdentity: consumedIdentity, context: context) {
            return rotated
        }

        let finalRead = try await readableSession(context)
        if let finalRead, provesPersistence(finalRead, of: rotated) {
            return finalRead
        }
        if let finalRead, SessionRefreshTokenIdentity(finalRead) == consumedIdentity {
            try await throwPersistenceAfterRotation(
                consumedIdentity: consumedIdentity,
                context: context
            )
        }
        // An absent value or a replacement is already safe from destructive action.
        throw SessionRefreshError.persistenceAfterRotation
    }

    private static func attemptConditionalPersist(
        _ session: StoredSession,
        consumedIdentity: SessionRefreshTokenIdentity,
        context: SessionTransactionContext
    ) async -> Bool {
        do {
            return try await context.set(session, ifRefreshTokenMatches: consumedIdentity)
        } catch {
            // A throwing backend write may nevertheless have committed. The
            // caller always re-reads before deciding whether to retry or clear.
            return false
        }
    }

    private static func readableSession(
        _ context: SessionTransactionContext
    ) async throws -> StoredSession? {
        do {
            return try await context.get()
        } catch {
            // With an unreadable backend there is no safe basis for retrying a
            // write or clearing a credential.
            throw SessionRefreshError.persistenceAfterRotation
        }
    }

    private static func provesPersistence(_ stored: StoredSession, of rotated: StoredSession) -> Bool {
        SessionRefreshTokenIdentity(stored) == SessionRefreshTokenIdentity(rotated)
    }

    private static func assess(
        session: StoredSession?,
        marginSeconds: Int,
        now: @Sendable () -> Date
    ) -> SessionRefreshAssessment {
        guard let session else {
            return SessionRefreshAssessment(session: nil, needsRefresh: false, sessionExpired: false)
        }

        guard let expiresAt = session.decodedToken.exp else {
            return SessionRefreshAssessment(session: session, needsRefresh: true, sessionExpired: true)
        }

        let currentTime = now()
        let expired = expiresAt <= currentTime
        if marginSeconds == 0 {
            return SessionRefreshAssessment(session: session, needsRefresh: true, sessionExpired: expired)
        }

        let remaining = expiresAt.timeIntervalSince(currentTime)
        return SessionRefreshAssessment(
            session: session,
            needsRefresh: remaining <= TimeInterval(max(marginSeconds, 0)),
            sessionExpired: expired
        )
    }

}

private struct SessionRefreshEnvironment: Sendable {
    let auth: AuthClient
    let marginSeconds: Int
    let now: @Sendable () -> Date
    let sleeper: SessionRefreshSleeper
    let retryBudget: SessionRefreshRetryBudget
}

private final class SessionRefreshRetryBudget: @unchecked Sendable {
    private let lock = NSLock()
    private var isAvailable = true

    func consume() -> Bool {
        lock.withLock {
            guard isAvailable else { return false }
            isAvailable = false
            return true
        }
    }
}

private struct SessionRefreshAssessment: Sendable {
    let session: StoredSession?
    let needsRefresh: Bool
    let sessionExpired: Bool
}

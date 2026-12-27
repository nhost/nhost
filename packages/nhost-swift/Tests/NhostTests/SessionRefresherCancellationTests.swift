import Foundation
import XCTest
@testable import Nhost

private actor RefreshCallbackState {
    private var released = false
    private var callbackObservedRelease: Bool?

    func markReleased() {
        released = true
    }

    func recordCallback() {
        callbackObservedRelease = released
    }

    func observedRelease() -> Bool? {
        callbackObservedRelease
    }
}

private struct RefreshCallbackTrackingCoordinator: SessionCoordinator {
    let base = ProcessLocalSessionCoordinator()
    let state: RefreshCallbackState

    func withCoordination<Result: Sendable>(
        _ operation: @Sendable () async throws -> Result
    ) async throws -> Result {
        do {
            let result = try await base.withCoordination(operation)
            await state.markReleased()
            return result
        } catch {
            await state.markReleased()
            throw error
        }
    }
}

private actor RefreshCompletionFlag {
    private var completed = false

    func markCompleted() {
        completed = true
    }

    func value() -> Bool {
        completed
    }
}

final class SessionRefresherCancellationTests: XCTestCase {
    func testRefreshCallbacksStartAfterCoordinationRelease() async throws {
        let expired = try StoredSession(try testAuthSession(exp: testNowSeconds - 1))
        let rotated = try testAuthSession(
            exp: testNowSeconds + 600,
            refreshToken: "rotated",
            refreshTokenId: "rotated-id"
        )
        let callbackState = RefreshCallbackState()
        let callbackSignal = CoordinationSignal()
        let coordinator = RefreshCallbackTrackingCoordinator(state: callbackState)
        let store = SessionStore(
            storage: MemorySessionStorageBackend(session: expired),
            coordinator: coordinator
        )
        let subscription = store.subscribe { _ in
            await callbackState.recordCallback()
            await callbackSignal.signal()
        }
        let responder = try RefreshResponder(outcomes: [.response(refreshSessionResponse(rotated))])
        let refresher = try makeRefresher(store: store, responder: responder)

        _ = try await refresher.refreshSession()
        await callbackSignal.wait()

        let observed = await callbackState.observedRelease()
        XCTAssertEqual(observed, true)
        await subscription.cancel()
    }

    func testCancellationWhileQueuedNeverIssuesAnExchange() async throws {
        let session = try StoredSession(testAuthSession(exp: testNowSeconds - 1))
        let mutex = AsyncSessionMutex()
        let store = SessionStore(
            storage: MemorySessionStorageBackend(session: session),
            coordinator: ProcessLocalSessionCoordinator(mutex: mutex)
        )
        let responder = RefreshResponder(outcomes: [])
        let refresher = try makeRefresher(store: store, responder: responder)
        let started = CoordinationSignal()
        let release = CoordinationSignal()
        let holder = Task {
            try await mutex.withLock {
                await started.signal()
                await release.wait()
            }
        }
        await started.wait()
        let request = Task { try await refresher.refreshSession() }
        for _ in 0..<10_000 where mutex.queuedWaiterCount == 0 { await Task.yield() }
        XCTAssertEqual(mutex.queuedWaiterCount, 1)
        request.cancel()
        do {
            _ = try await request.value
            XCTFail("Expected cancellation")
        } catch is CancellationError {}
        await release.signal()
        try await holder.value
        _ = try await store.withTransaction { try await $0.get() }
        let count = await responder.count()
        XCTAssertEqual(count, 0)
    }

    func testCancellingWaiterDoesNotCancelIssuedRotationOrDuplicateForcedRefresh() async throws {
        for margin in [0, 60] {
            let session = try StoredSession(testAuthSession(exp: testNowSeconds - 1))
            let rotated = try testAuthSession(
                exp: testNowSeconds + 600, refreshToken: "rotated", refreshTokenId: "rotated-id"
            )
            let mutex = AsyncSessionMutex()
            let store = SessionStore(
                storage: MemorySessionStorageBackend(session: session),
                coordinator: ProcessLocalSessionCoordinator(mutex: mutex)
            )
            let started = CoordinationSignal()
            let release = CoordinationSignal()
            let transport = ManagedRecordingTransport { _ in
                await started.signal()
                await release.wait()
                try Task.checkCancellation() // Like URLSession, this would discard the rotated response.
                return try refreshSessionResponse(rotated)
            }
            let refresher = SessionRefresher(
                auth: AuthClient(baseURL: managedAuthTestBaseURL, transport: transport),
                store: store, now: { Date(timeIntervalSince1970: TimeInterval(testNowSeconds)) }
            )
            let stopped = expectation(description: "initiator stopped waiting before transport completed")
            let first = Task {
                do {
                    _ = try await refresher.refreshSession(marginSeconds: margin)
                    XCTFail("Cancelled waiter must not report success")
                } catch { XCTAssertTrue(error is CancellationError) }
                stopped.fulfill()
            }
            await started.wait()
            first.cancel()
            await fulfillment(of: [stopped], timeout: 2)
            let second = Task { try await refresher.refreshSession(marginSeconds: margin) }
            for _ in 0..<10_000 where mutex.queuedWaiterCount == 0 { await Task.yield() }
            XCTAssertEqual(mutex.queuedWaiterCount, 1)
            await release.signal()
            let result = try await second.value
            let stored = try await store.get()
            let requests = await transport.requests()
            XCTAssertEqual(result?.refreshToken, rotated.refreshToken)
            XCTAssertEqual(stored?.refreshToken, rotated.refreshToken)
            XCTAssertEqual(requests.count, 1)
        }
    }

    func testCancellationCannotUndoSignOutOrAReplacement() async throws {
        for replace in [false, true] {
            let expired = try StoredSession(testAuthSession(exp: testNowSeconds - 1))
            let replacement = try StoredSession(testAuthSession(
                refreshToken: "replacement", refreshTokenId: "replacement-id"
            ))
            let backend = MemorySessionStorageBackend(session: expired)
            let started = CoordinationSignal()
            let release = CoordinationSignal()
            let transport = ManagedRecordingTransport { request in
                if request.url.path == "/v1/signout" {
                    let body = try NhostJSON.restDecoder.decode(AuthSignOutRequest.self, from: XCTUnwrap(request.body))
                    XCTAssertEqual(body.refreshToken, "rotated")
                    return NhostRawResponse(status: 200, body: try NhostJSON.restEncoder.encode(AuthOKResponse.ok))
                }
                XCTAssertEqual(request.url.path, "/v1/token")
                await started.signal()
                await release.wait()
                try Task.checkCancellation()
                return try refreshSessionResponse(testAuthSession(
                    refreshToken: "rotated", refreshTokenId: "rotated-id"
                ))
            }
            let client = createClient(NhostClientOptions(
                authURL: managedAuthTestBaseURL,
                sessionManagement: .processLocal(storage: backend), transport: transport
            ))
            let first = Task {
                _ = try await client.auth.refreshToken(body: AuthRefreshTokenRequest(refreshToken: expired.refreshToken))
            }
            await started.wait()
            first.cancel()
            if replace { try await backend.set(replacement) } // Simulate an out-of-band writer.
            await release.signal()
            do {
                try await first.value
                XCTFail("Expected cancellation")
            } catch is CancellationError {}
            if replace {
                // A coordinated barrier proves the cancelled exchange has settled.
                let current = try await client.sessionStore.withTransaction { try await $0.get() }
                XCTAssertEqual(current?.refreshToken, replacement.refreshToken)
            } else {
                _ = try await client.auth.signOut(body: AuthSignOutRequest())
                let current = try await backend.get()
                XCTAssertNil(current)
            }
        }
    }

    func testCancellationDuringProactiveRefreshNeverSendsDownstreamRequest() async throws {
        try await assertCancelledProactiveRefresh { client in _ = try await client.auth.getUser() }
        try await assertCancelledProactiveRefresh { client in
            _ = try await client.auth.changeUserPassword(body: AuthUserPasswordRequest(newPassword: "fixture"))
        }
    }

    private func assertCancelledProactiveRefresh(
        _ operation: @escaping @Sendable (NhostClient) async throws -> Void
    ) async throws {
        let session = try StoredSession(testAuthSession(exp: testNowSeconds - 1))
        let started = CoordinationSignal()
        let release = CoordinationSignal()
        let transport = ManagedRecordingTransport { _ in
            await started.signal()
            await release.wait()
            try Task.checkCancellation()
            return try refreshSessionResponse(testAuthSession(refreshToken: "rotated", refreshTokenId: "new-id"))
        }
        let client = createClient(NhostClientOptions(
            authURL: managedAuthTestBaseURL,
            sessionManagement: .processLocal(storage: MemorySessionStorageBackend(session: session)),
            transport: transport
        ))
        let request = Task { try await operation(client) }
        await started.wait()
        request.cancel()
        await release.signal()
        do {
            try await request.value
            XCTFail("Expected cancellation")
        } catch is CancellationError {}
        let current = try await client.sessionStore.withTransaction { try await $0.get() }
        XCTAssertEqual(current?.refreshToken, "rotated")
        let requests = await transport.requests()
        XCTAssertEqual(requests.map(\.url.path), ["/v1/token"])
    }

    func testCancellationIgnoringTransportRetainsOwnershipUntilReturn() async throws {
        let expired = try StoredSession(try testAuthSession(exp: testNowSeconds - 1))
        let coordinator = ProcessLocalSessionCoordinator()
        let store = SessionStore(
            storage: MemorySessionStorageBackend(session: expired),
            coordinator: coordinator
        )
        let started = CoordinationSignal()
        let release = CoordinationSignal()
        let completion = RefreshCompletionFlag()
        let auth = AuthClient(
            baseURL: try XCTUnwrap(URL(string: "https://auth.example.test/v1")),
            transport: StubTransport { _ in
                await started.signal()
                await release.wait()
                throw FetchError.transport("ignored cancellation")
            }
        )
        let refresher = SessionRefresher(auth: auth, store: store) {
            Date(timeIntervalSince1970: TimeInterval(testNowSeconds))
        }

        let refreshTask = Task {
            try await refresher.refreshSession()
        }
        await started.wait()
        refreshTask.cancel()
        let competitor = Task {
            _ = try await coordinator.withCoordination {
                await completion.markCompleted()
            }
        }
        try await Task.sleep(nanoseconds: 20_000_000)
        let completedWhileTransportBlocked = await completion.value()
        XCTAssertFalse(completedWhileTransportBlocked)

        await release.signal()
        do {
            _ = try await refreshTask.value
            XCTFail("Expected cancellation")
        } catch is CancellationError {
            // Expected.
        }
        _ = try await competitor.value
        let completedAfterReturn = await completion.value()
        XCTAssertTrue(completedAfterReturn)
    }
}

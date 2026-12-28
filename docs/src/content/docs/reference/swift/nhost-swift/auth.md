---
title: Authentication in Swift
description: Sign up and sign in with Nhost Auth, complete MFA and PKCE flows, handle typed errors, and sign out in Swift.
sidebar:
  label: Auth
---

Use `nhost.auth` on a [managed client](./main#client-factories). When Auth returns a session, the client stores it for subsequent requests. A successful request doesn't always mean the user has signed in. Check the response from this attempt rather than assuming an existing stored session belongs to the new user.

## Sign up with email and password

Pass `email` and `password` from your form. `AuthSignUpOptions` accepts a display name, locale, metadata, roles, and a redirect URL. Your project's Auth settings determine which roles and redirects users can request.

```swift
let signUp = try await nhost.auth.signUpEmailPassword(
    body: AuthSignUpEmailPasswordRequest(
        email: email,
        password: password,
        options: AuthSignUpOptions(
            displayName: "Ada Lovelace",
            metadata: ["favoriteNumber": .integer(7)]
        )
    )
)
if signUp.body.session == nil {
    print("Check your email to finish signing up")
}
```

If the project requires email verification, complete the verification flow before making protected requests. For an app redirect, pass a `codeChallenge` and follow the [PKCE flow](#provider-redirects-and-pkce).

## Sign in and complete MFA

For an existing account, use `signInEmailPassword` instead of signing up. The response can contain either a session or an MFA challenge. For TOTP, keep the ticket while the user enters the one-time password.

```swift
let signIn = try await nhost.auth.signInEmailPassword(
    body: AuthSignInEmailPasswordRequest(email: email, password: password)
)

if signIn.body.session != nil {
    let profile = try await nhost.auth.getUser()
    print(profile.body.displayName)
} else if signIn.body.mfa != nil {
    print("Enter your authenticator code")
}
```

After the user supplies `otp`, pass it with the original ticket:

```swift
if let challenge = signIn.body.mfa {
    let verified = try await nhost.auth.verifySignInMfaTotp(
        body: AuthSignInMfaTotpRequest(ticket: challenge.ticket, otp: otp)
    )
    if verified.body.session != nil {
        print("Signed in")
    }
}
```

For anonymous sign-in, enable it in your project and call `try await nhost.auth.signInAnonymous()`. `AuthUser.metadata` can be `nil`, including for anonymous users. Use `user.metadata ?? [:]` if your app treats missing metadata as an empty map.

## Provider redirects and PKCE

The URL builders return a `URL`. They don't open a browser, follow a redirect, or save the verifier. For a provider you enabled, register an allowed redirect URL that your app handles. Generate a new [PKCE pair](/products/auth/pkce) for each attempt.

```swift
let pair = PKCE.generatePair()
let state = UUID().uuidString
let signInURL = try nhost.auth.signInProviderURL(
    provider: .github,
    query: AuthSignInProviderQuery(
        codeChallenge: pair.challenge,
        redirectTo: "https://app.example.com/auth/callback",
        state: state
    )
)
```

Keep `pair.verifier` private and associate it with the pending attempt. Open `signInURL` in a system browser session. Validate the callback URL and returned state against the pending attempt, handle provider errors, then exchange the returned `code` with the **original** verifier:

```swift
let exchange = try await nhost.auth.tokenExchange(
    body: AuthTokenExchangeRequest(code: code, codeVerifier: pair.verifier)
)
if exchange.body.session != nil {
    print("Signed in")
}
```

Discard the pending state and verifier when the attempt ends. Don't log the redirect URL, code, verifier, or tokens. `PKCE.generateCodeVerifier()` and `PKCE.generateCodeChallenge(from:)` are available separately.

## Sign out

On a managed client, `signOut` uses the current stored credentials. A successful sign-out or password change clears the local session. `clearSession()` only removes the local session; it doesn't revoke a refresh token on the server.

```swift
if try await nhost.getUserSession() != nil {
    _ = try await nhost.auth.signOut(body: AuthSignOutRequest())
}
```

Use `AuthSignOutRequest(all: true)` to sign out across devices. This doesn't revoke personal access tokens or tokens issued to OAuth2 clients. See [sessions](./session) for refresh, observation, and Keychain behavior.

## Handle Auth errors

Catch `FetchError.http` and decode `AuthErrorResponse` to handle a specific Auth error. A failure during automatic refresh can prevent the requested operation from running. Check `origin` before treating a status code as a failure of that operation.

```swift
do {
    _ = try await nhost.auth.signInEmailPassword(
        body: AuthSignInEmailPasswordRequest(email: email, password: password)
    )
} catch let FetchError.http(error) {
    guard error.origin == .request,
          error.decodedBody(AuthErrorResponse.self)?.error == .invalidEmailPassword
    else { throw error }
    print("Check your email and password")
}
```

See [shared errors](./fetch#handle-errors) for cancellation, network, and decoding failures.

## AuthClient methods

See the [`AuthClient` reference](./api/auth#authclient) for signatures and links to the [request and response models](./api/auth-models). The SDK generates this client from the [Auth API](/reference/auth).

HTTP methods are `async throws`, accept optional `extraHeaders: [String: String]`, and return `NhostResponse<T>`. Read `response.body` for the value of type `T`. Methods ending in `URL` build a URL synchronously and can throw on encoding errors.

---
title: Auth
---

This is the main module to interact with Nhost's Auth service.
Typically you would use this module via the main [Nhost client](./main#createclient)
but you can also use it directly if you have a specific use case.

# Import

You can import and use this package with:

```ts
import { createAPIClient } from "@nhost/nhost-js/auth";
```

# Usage

```ts
import { createClient } from "@nhost/nhost-js";

const nhost = createClient({
  subdomain,
  region,
});

await nhost.auth.signUpEmailPassword({
  email,
  password,
});
```

# Error handling

The SDK will throw errors in most operations if the request returns a status >=300 or
if the request fails entirely (i.e., due to network errors). The type of the error
will be a `FetchError<ErrorResponse>`:

```ts
import { createClient } from "@nhost/nhost-js";
import { FetchError } from "@nhost/nhost-js/fetch";

const nhost = createClient({
  subdomain,
  region,
});

try {
  await nhost.auth.signInEmailPassword({
    email,
    password,
  });
} catch (err) {
  if (!(err instanceof FetchError)) {
    throw err; // Re-throw if it's not a FetchError
  }

  console.log("Error:", err);
  // Error: {
  //   body: {
  //     error: 'invalid-email-password',
  //     message: 'Incorrect email or password',
  //     status: 401
  //   },
  //   status: 401,
  //   headers: {
  //     'content-length': '88',
  //     'content-type': 'application/json',
  //     date: 'Mon, 12 May 2025 08:08:28 GMT'
  //   }
  // }

  // error handling...
}
```

This type extends the standard `Error` type so if you want to just log the error you can
do so like this:

```ts
import { createClient } from "@nhost/nhost-js";
import { FetchError } from "@nhost/nhost-js/fetch";

const nhost = createClient({
  subdomain,
  region,
});

try {
  await nhost.auth.signInEmailPassword({
    email,
    password,
  });
} catch (err) {
  if (!(err instanceof Error)) {
    throw err; // Re-throw if it's not an Error
  }

  console.log("Error:", err.message);
  // Error: Incorrect email or password
}
```

# Interfaces

## AuthenticationExtensionsClientOutputs

Map of extension outputs from the client

### Properties

#### appid?

```ts
appid?: boolean;
```

Application identifier extension output

#### credProps?

```ts
credProps?: CredentialPropertiesOutput;
```

Credential properties extension output

#### hmacCreateSecret?

```ts
hmacCreateSecret?: boolean;
```

HMAC secret extension output

---

## AuthenticatorAssertionResponse

### Properties

#### authenticatorData

```ts
authenticatorData: string;
```

(`string`) - Base64url encoded authenticator data

#### clientDataJSON

```ts
clientDataJSON: string;
```

(`string`) - Base64url encoded client data JSON

#### signature

```ts
signature: string;
```

(`string`) - Base64url encoded assertion signature

#### userHandle?

```ts
userHandle?: string;
```

Base64url encoded user handle

---

## AuthenticatorAttestationResponse

### Properties

#### attestationObject

```ts
attestationObject: string;
```

(`string`) - Base64url-encoded binary data

- Format - byte

#### authenticatorData?

```ts
authenticatorData?: string;
```

Base64url-encoded binary data
Format - byte

#### clientDataJSON

```ts
clientDataJSON: string;
```

(`string`) - Base64url-encoded binary data

- Format - byte

#### publicKey?

```ts
publicKey?: string;
```

Base64url-encoded binary data
Format - byte

#### publicKeyAlgorithm?

```ts
publicKeyAlgorithm?: number;
```

The public key algorithm identifier
Format - int64

#### transports?

```ts
transports?: string[];
```

The authenticator transports

---

## AuthenticatorSelection

### Properties

#### authenticatorAttachment?

```ts
authenticatorAttachment?: AuthenticatorAttachment;
```

The authenticator attachment modality

#### requireResidentKey?

```ts
requireResidentKey?: boolean;
```

Whether the authenticator must create a client-side-resident public key credential source

#### residentKey?

```ts
residentKey?: ResidentKeyRequirement;
```

The resident key requirement

#### userVerification?

```ts
userVerification?: UserVerificationRequirement;
```

A requirement for user verification for the operation

---

## Client

### Properties

#### baseURL

```ts
baseURL: string;
```

### Methods

#### addSecurityKey()

```ts
addSecurityKey(options?: RequestInit): Promise<FetchResponse<PublicKeyCredentialCreationOptions>>;
```

Summary: Initialize adding of a new webauthn security key
Start the process of adding a new WebAuthn security key to the user's account. Returns a challenge that must be completed by the user's authenticator device. Requires elevated permissions.

This method may return different T based on the response code:

- 200: PublicKeyCredentialCreationOptions

##### Parameters

| Parameter  | Type          |
| ---------- | ------------- |
| `options?` | `RequestInit` |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;[`PublicKeyCredentialCreationOptions`](#publickeycredentialcreationoptions)&gt;&gt;

#### changeUserEmail()

```ts
changeUserEmail(body: UserEmailChangeRequest, options?: RequestInit): Promise<FetchResponse<"OK">>;
```

Summary: Change user email
Request to change the authenticated user's email address. A verification email will be sent to the new address to confirm the change. Requires elevated permissions.

This method may return different T based on the response code:

- 200: OKResponse

##### Parameters

| Parameter  | Type                                                |
| ---------- | --------------------------------------------------- |
| `body`     | [`UserEmailChangeRequest`](#useremailchangerequest) |
| `options?` | `RequestInit`                                       |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;`"OK"`&gt;&gt;

#### changeUserMfa()

```ts
changeUserMfa(options?: RequestInit): Promise<FetchResponse<TotpGenerateResponse>>;
```

Summary: Generate TOTP secret
Generate a Time-based One-Time Password (TOTP) secret for setting up multi-factor authentication

This method may return different T based on the response code:

- 200: TotpGenerateResponse

##### Parameters

| Parameter  | Type          |
| ---------- | ------------- |
| `options?` | `RequestInit` |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;[`TotpGenerateResponse`](#totpgenerateresponse)&gt;&gt;

#### changeUserPassword()

```ts
changeUserPassword(body: UserPasswordRequest, options?: RequestInit): Promise<FetchResponse<"OK">>;
```

Summary: Change user password
Change the user's password. The user must be authenticated with elevated permissions or provide a valid password reset ticket.

All of the user's existing sessions are revoked atomically as part of this operation, including the session used to make the request. Clients must treat the user as signed out after a successful response and obtain a new session via sign-in.

This method may return different T based on the response code:

- 200: OKResponse

##### Parameters

| Parameter  | Type                                          |
| ---------- | --------------------------------------------- |
| `body`     | [`UserPasswordRequest`](#userpasswordrequest) |
| `options?` | `RequestInit`                                 |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;`"OK"`&gt;&gt;

#### changeUserPhoneNumber()

```ts
changeUserPhoneNumber(body: UserPhoneNumberChangeRequest, options?: RequestInit): Promise<FetchResponse<"OK">>;
```

Summary: Change user phone number
Request to change the authenticated user's phone number. A one-time password is sent
via SMS to the new phone number; complete the change by calling
`/user/phone-number/change/verify` with the OTP. The current `phone_number` is left
unchanged until verification succeeds. Requires elevated permissions.

This method may return different T based on the response code:

- 200: OKResponse

##### Parameters

| Parameter  | Type                                                            |
| ---------- | --------------------------------------------------------------- |
| `body`     | [`UserPhoneNumberChangeRequest`](#userphonenumberchangerequest) |
| `options?` | `RequestInit`                                                   |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;`"OK"`&gt;&gt;

#### completeLinkOidc()

```ts
completeLinkOidc(
   provider: string,
   body: CompleteLinkOidcRequest,
   options?: RequestInit
): Promise<FetchResponse<"OK">>;
```

Summary: Complete linking a custom OIDC identity
Attach the verified identity using the link code and the original PKCE verifier. Authenticate as the same user who started the flow, with elevated permissions when required. When the application supplies state, verify the returned state before completing the link.

This method may return different T based on the response code:

- 200: OKResponse

##### Parameters

| Parameter  | Type                                                  |
| ---------- | ----------------------------------------------------- |
| `provider` | `string`                                              |
| `body`     | [`CompleteLinkOidcRequest`](#completelinkoidcrequest) |
| `options?` | `RequestInit`                                         |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;`"OK"`&gt;&gt;

#### createPAT()

```ts
createPAT(body: CreatePATRequest, options?: RequestInit): Promise<FetchResponse<CreatePATResponse>>;
```

Summary: Create a Personal Access Token (PAT)
Generate a new Personal Access Token for programmatic API access. PATs are long-lived tokens that can be used instead of regular authentication for automated systems. Requires elevated permissions.

This method may return different T based on the response code:

- 200: CreatePATResponse

##### Parameters

| Parameter  | Type                                    |
| ---------- | --------------------------------------- |
| `body`     | [`CreatePATRequest`](#createpatrequest) |
| `options?` | `RequestInit`                           |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;[`CreatePATResponse`](#createpatresponse)&gt;&gt;

#### deanonymizeUser()

```ts
deanonymizeUser(body: UserDeanonymizeRequest, options?: RequestInit): Promise<FetchResponse<"OK">>;
```

Summary: Deanonymize an anonymous user
Convert an anonymous user to a regular user by adding email and optionally password credentials. A confirmation email will be sent if the server is configured to do so.

This method may return different T based on the response code:

- 200: OKResponse

##### Parameters

| Parameter  | Type                                                |
| ---------- | --------------------------------------------------- |
| `body`     | [`UserDeanonymizeRequest`](#userdeanonymizerequest) |
| `options?` | `RequestInit`                                       |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;`"OK"`&gt;&gt;

#### deanonymizeUserSms()

```ts
deanonymizeUserSms(body: UserDeanonymizeSmsRequest, options?: RequestInit): Promise<FetchResponse<"OK">>;
```

Summary: Deanonymize an anonymous user with SMS OTP
Convert an anonymous user to a regular user by adding a phone number. A one-time password is sent to the
phone number; the user completes verification by calling `/signin/passwordless/sms/otp` with the OTP, which
marks the phone number as verified and returns a session.

This method may return different T based on the response code:

- 200: OKResponse

##### Parameters

| Parameter  | Type                                                      |
| ---------- | --------------------------------------------------------- |
| `body`     | [`UserDeanonymizeSmsRequest`](#userdeanonymizesmsrequest) |
| `options?` | `RequestInit`                                             |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;`"OK"`&gt;&gt;

#### elevateOTPEmail()

```ts
elevateOTPEmail(options?: RequestInit): Promise<FetchResponse<"OK">>;
```

Summary: Request a one-time password by email to elevate an already signed in user
Send a one-time password to the signed in user's email address to start elevation

This method may return different T based on the response code:

- 200: OKResponse

##### Parameters

| Parameter  | Type          |
| ---------- | ------------- |
| `options?` | `RequestInit` |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;`"OK"`&gt;&gt;

#### elevateOTPSms()

```ts
elevateOTPSms(options?: RequestInit): Promise<FetchResponse<"OK">>;
```

Summary: Request a one-time password by SMS to elevate an already signed in user
Send a one-time password to the signed in user's verified phone number to start elevation

This method may return different T based on the response code:

- 200: OKResponse

##### Parameters

| Parameter  | Type          |
| ---------- | ------------- |
| `options?` | `RequestInit` |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;`"OK"`&gt;&gt;

#### elevateTotp()

```ts
elevateTotp(body: ElevateTotpRequest, options?: RequestInit): Promise<FetchResponse<SessionPayload>>;
```

Summary: Elevate access for an already signed in user using TOTP MFA
Verify a TOTP code to elevate the permissions of an already signed in user

This method may return different T based on the response code:

- 200: SessionPayload

##### Parameters

| Parameter  | Type                                        |
| ---------- | ------------------------------------------- |
| `body`     | [`ElevateTotpRequest`](#elevatetotprequest) |
| `options?` | `RequestInit`                               |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;[`SessionPayload`](#sessionpayload)&gt;&gt;

#### elevateWebauthn()

```ts
elevateWebauthn(options?: RequestInit): Promise<FetchResponse<PublicKeyCredentialRequestOptions>>;
```

Summary: Elevate access for an already signed in user using FIDO2 Webauthn
Generate a Webauthn challenge for elevating user permissions

This method may return different T based on the response code:

- 200: PublicKeyCredentialRequestOptions

##### Parameters

| Parameter  | Type          |
| ---------- | ------------- |
| `options?` | `RequestInit` |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;[`PublicKeyCredentialRequestOptions`](#publickeycredentialrequestoptions)&gt;&gt;

#### getElevationMethods()

```ts
getElevationMethods(options?: RequestInit): Promise<FetchResponse<ElevationMethodsResponse>>;
```

Summary: Get available elevation methods
List the authenticated user's available elevation methods, whether elevation is required under the configured mode, and whether the current session is elevated.

This method may return different T based on the response code:

- 200: ElevationMethodsResponse

##### Parameters

| Parameter  | Type          |
| ---------- | ------------- |
| `options?` | `RequestInit` |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;[`ElevationMethodsResponse`](#elevationmethodsresponse)&gt;&gt;

#### getJWKs()

```ts
getJWKs(options?: RequestInit): Promise<FetchResponse<JWKSet>>;
```

Summary: Get public keys for JWT verification in JWK Set format
Retrieve the JSON Web Key Set (JWKS) containing public keys used to verify JWT signatures. This endpoint is used by clients to validate access tokens.

This method may return different T based on the response code:

- 200: JWKSet

##### Parameters

| Parameter  | Type          |
| ---------- | ------------- |
| `options?` | `RequestInit` |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;[`JWKSet`](#jwkset)&gt;&gt;

#### getOAuthAuthorizationServer()

```ts
getOAuthAuthorizationServer(options?: RequestInit): Promise<FetchResponse<OAuth2DiscoveryResponse>>;
```

Summary: OAuth2 Authorization Server Metadata
Returns the Authorization Server Metadata (RFC 8414). Same content as OpenID Discovery.

This method may return different T based on the response code:

- 200: OAuth2DiscoveryResponse

##### Parameters

| Parameter  | Type          |
| ---------- | ------------- |
| `options?` | `RequestInit` |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;[`OAuth2DiscoveryResponse`](#oauth2discoveryresponse)&gt;&gt;

#### getOpenIDConfiguration()

```ts
getOpenIDConfiguration(options?: RequestInit): Promise<FetchResponse<OAuth2DiscoveryResponse>>;
```

Summary: OpenID Connect Discovery
Returns the OpenID Provider Metadata (RFC 8414)

This method may return different T based on the response code:

- 200: OAuth2DiscoveryResponse

##### Parameters

| Parameter  | Type          |
| ---------- | ------------- |
| `options?` | `RequestInit` |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;[`OAuth2DiscoveryResponse`](#oauth2discoveryresponse)&gt;&gt;

#### getProviderTokens()

```ts
getProviderTokens(provider: SignInProvider, options?: RequestInit): Promise<FetchResponse<ProviderSession>>;
```

Summary: Retrieve OAuth2 provider tokens from callback
After successful OAuth2 authentication, retrieve the provider session containing access token, refresh token, and expiration information for the specified provider. To ensure the data isn't stale this endpoint must be called immediately after the OAuth callback to obtain the tokens. The session is cleared from the database during this call, so subsequent calls will fail without going through the sign-in flow again. It is the user's responsibility to store the session safely (e.g., in browser local storage).

This method may return different T based on the response code:

- 200: ProviderSession

##### Parameters

| Parameter  | Type                                |
| ---------- | ----------------------------------- |
| `provider` | [`SignInProvider`](#signinprovider) |
| `options?` | `RequestInit`                       |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;[`ProviderSession`](#providersession)&gt;&gt;

#### getUser()

```ts
getUser(options?: RequestInit): Promise<FetchResponse<User>>;
```

Summary: Get user information
Retrieve the authenticated user's profile information including roles, metadata, and account status.

This method may return different T based on the response code:

- 200: User

##### Parameters

| Parameter  | Type          |
| ---------- | ------------- |
| `options?` | `RequestInit` |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;[`User`](#user-2)&gt;&gt;

#### getVersion()

```ts
getVersion(options?: RequestInit): Promise<FetchResponse<GetVersionResponse200>>;
```

Summary: Get service version
Retrieve version information about the authentication service

This method may return different T based on the response code:

- 200: GetVersionResponse200

##### Parameters

| Parameter  | Type          |
| ---------- | ------------- |
| `options?` | `RequestInit` |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;[`GetVersionResponse200`](#getversionresponse200)&gt;&gt;

#### healthCheckGet()

```ts
healthCheckGet(options?: RequestInit): Promise<FetchResponse<"OK">>;
```

Summary: Health check (GET)
Verify if the authentication service is operational using GET method

This method may return different T based on the response code:

- 200: OKResponse

##### Parameters

| Parameter  | Type          |
| ---------- | ------------- |
| `options?` | `RequestInit` |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;`"OK"`&gt;&gt;

#### healthCheckHead()

```ts
healthCheckHead(options?: RequestInit): Promise<FetchResponse<void>>;
```

Summary: Health check (HEAD)
Verify if the authentication service is operational using HEAD method

This method may return different T based on the response code:

- 200: void

##### Parameters

| Parameter  | Type          |
| ---------- | ------------- |
| `options?` | `RequestInit` |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;`void`&gt;&gt;

#### linkIdToken()

```ts
linkIdToken(body: LinkIdTokenRequest, options?: RequestInit): Promise<FetchResponse<"OK">>;
```

Summary: Link a user account with the provider's account using an id token
Link the authenticated user's account with an external OAuth provider account using an ID token. Requires elevated permissions.

This method may return different T based on the response code:

- 200: OKResponse

##### Parameters

| Parameter  | Type                                        |
| ---------- | ------------------------------------------- |
| `body`     | [`LinkIdTokenRequest`](#linkidtokenrequest) |
| `options?` | `RequestInit`                               |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;`"OK"`&gt;&gt;

#### linkOidc()

```ts
linkOidc(
   provider: string,
   body: LinkOidcRequest,
   options?: RequestInit
): Promise<FetchResponse<LinkOidcResponse>>;
```

Summary: Start linking a custom OIDC identity
Start linking an identity from the configured OIDC provider to the authenticated account. Use the Auth session access token, with elevated permissions when required. Generate an S256 PKCE challenge and keep its verifier in the application. Navigate to the returned redirect URL, then send the `linkCode` from the application redirect and the verifier to `POST /link/oidc/{provider}/complete`.

This method may return different T based on the response code:

- 200: LinkOidcResponse

##### Parameters

| Parameter  | Type                                  |
| ---------- | ------------------------------------- |
| `provider` | `string`                              |
| `body`     | [`LinkOidcRequest`](#linkoidcrequest) |
| `options?` | `RequestInit`                         |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;[`LinkOidcResponse`](#linkoidcresponse)&gt;&gt;

#### oauth2AuthorizePostURL()

```ts
oauth2AuthorizePostURL(body: Oauth2AuthorizePostBody, options?: RequestInit): string;
```

Summary: OAuth2 Authorization Endpoint (POST)
Initiates an OAuth2 authorization code flow via POST. Validates the request and redirects to the login UI for user authentication and consent.

As this method is a redirect, it returns a URL string instead of a Promise

##### Parameters

| Parameter  | Type                                                  |
| ---------- | ----------------------------------------------------- |
| `body`     | [`Oauth2AuthorizePostBody`](#oauth2authorizepostbody) |
| `options?` | `RequestInit`                                         |

##### Returns

`string`

#### oauth2AuthorizeURL()

```ts
oauth2AuthorizeURL(params?: Oauth2AuthorizeParams, options?: RequestInit): string;
```

Summary: OAuth2 Authorization Endpoint
Initiates an OAuth2 authorization code flow. Validates the request and redirects to the login UI for user authentication and consent.

As this method is a redirect, it returns a URL string instead of a Promise

##### Parameters

| Parameter  | Type                                              |
| ---------- | ------------------------------------------------- |
| `params?`  | [`Oauth2AuthorizeParams`](#oauth2authorizeparams) |
| `options?` | `RequestInit`                                     |

##### Returns

`string`

#### oauth2Introspect()

```ts
oauth2Introspect(body: OAuth2IntrospectRequest, options?: RequestInit): Promise<FetchResponse<OAuth2IntrospectResponse>>;
```

Summary: OAuth2 Token Introspection (RFC 7662)
Introspect a token to determine its current state and metadata.

This method may return different T based on the response code:

- 200: OAuth2IntrospectResponse

##### Parameters

| Parameter  | Type                                                  |
| ---------- | ----------------------------------------------------- |
| `body`     | [`OAuth2IntrospectRequest`](#oauth2introspectrequest) |
| `options?` | `RequestInit`                                         |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;[`OAuth2IntrospectResponse`](#oauth2introspectresponse)&gt;&gt;

#### oauth2Jwks()

```ts
oauth2Jwks(options?: RequestInit): Promise<FetchResponse<OAuth2JWKSResponse>>;
```

Summary: OAuth2 Provider JWKS Endpoint
Returns the JSON Web Key Set containing public keys used for OAuth2/OIDC token signing.

This method may return different T based on the response code:

- 200: OAuth2JWKSResponse

##### Parameters

| Parameter  | Type          |
| ---------- | ------------- |
| `options?` | `RequestInit` |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;[`OAuth2JWKSResponse`](#oauth2jwksresponse)&gt;&gt;

#### oauth2LoginGet()

```ts
oauth2LoginGet(params?: Oauth2LoginGetParams, options?: RequestInit): Promise<FetchResponse<OAuth2LoginResponse>>;
```

Summary: Get authorization request details for consent screen
Called by the consent UI to get details about the pending authorization request.

This method may return different T based on the response code:

- 200: OAuth2LoginResponse

##### Parameters

| Parameter  | Type                                            |
| ---------- | ----------------------------------------------- |
| `params?`  | [`Oauth2LoginGetParams`](#oauth2logingetparams) |
| `options?` | `RequestInit`                                   |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;[`OAuth2LoginResponse`](#oauth2loginresponse)&gt;&gt;

#### oauth2LoginPost()

```ts
oauth2LoginPost(body: OAuth2LoginRequest, options?: RequestInit): Promise<FetchResponse<OAuth2LoginCompleteResponse>>;
```

Summary: Complete login/consent for an authorization request
Called by the consent UI after user authenticates and consents. Sets the user on the auth request and redirects back to the client with an authorization code.

This method may return different T based on the response code:

- 200: OAuth2LoginCompleteResponse

##### Parameters

| Parameter  | Type                                        |
| ---------- | ------------------------------------------- |
| `body`     | [`OAuth2LoginRequest`](#oauth2loginrequest) |
| `options?` | `RequestInit`                               |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;[`OAuth2LoginCompleteResponse`](#oauth2logincompleteresponse)&gt;&gt;

#### oauth2Revoke()

```ts
oauth2Revoke(body: OAuth2RevokeRequest, options?: RequestInit): Promise<FetchResponse<void>>;
```

Summary: OAuth2 Token Revocation (RFC 7009)
Revoke an access token or refresh token.

This method may return different T based on the response code:

- 200: void

##### Parameters

| Parameter  | Type                                          |
| ---------- | --------------------------------------------- |
| `body`     | [`OAuth2RevokeRequest`](#oauth2revokerequest) |
| `options?` | `RequestInit`                                 |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;`void`&gt;&gt;

#### oauth2Token()

```ts
oauth2Token(body: OAuth2TokenRequest, options?: RequestInit): Promise<FetchResponse<OAuth2TokenResponse>>;
```

Summary: OAuth2 Token Endpoint
Exchange an authorization code for tokens, or refresh an existing token. Supports grant_type authorization_code and refresh_token.

This method may return different T based on the response code:

- 200: OAuth2TokenResponse

##### Parameters

| Parameter  | Type                                        |
| ---------- | ------------------------------------------- |
| `body`     | [`OAuth2TokenRequest`](#oauth2tokenrequest) |
| `options?` | `RequestInit`                               |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;[`OAuth2TokenResponse`](#oauth2tokenresponse)&gt;&gt;

#### oauth2UserinfoGet()

```ts
oauth2UserinfoGet(options?: RequestInit): Promise<FetchResponse<OAuth2UserinfoResponse>>;
```

Summary: OpenID Connect UserInfo Endpoint (GET)
Returns claims about the authenticated user based on the access token scopes.

This method may return different T based on the response code:

- 200: OAuth2UserinfoResponse

##### Parameters

| Parameter  | Type          |
| ---------- | ------------- |
| `options?` | `RequestInit` |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;[`OAuth2UserinfoResponse`](#oauth2userinforesponse)&gt;&gt;

#### oauth2UserinfoPost()

```ts
oauth2UserinfoPost(options?: RequestInit): Promise<FetchResponse<OAuth2UserinfoResponse>>;
```

Summary: OpenID Connect UserInfo Endpoint (POST)
Returns claims about the authenticated user based on the access token scopes.

This method may return different T based on the response code:

- 200: OAuth2UserinfoResponse

##### Parameters

| Parameter  | Type          |
| ---------- | ------------- |
| `options?` | `RequestInit` |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;[`OAuth2UserinfoResponse`](#oauth2userinforesponse)&gt;&gt;

#### pushChainFunction()

```ts
pushChainFunction(chainFunction: ChainFunction): void;
```

Add a middleware function to the fetch chain

##### Parameters

| Parameter       | Type                                      | Description                    |
| --------------- | ----------------------------------------- | ------------------------------ |
| `chainFunction` | [`ChainFunction`](./fetch#chainfunction) | The middleware function to add |

##### Returns

`void`

#### refreshProviderToken()

```ts
refreshProviderToken(
   provider: SignInProvider,
   body: RefreshProviderTokenRequest,
   options?: RequestInit
): Promise<FetchResponse<ProviderSession>>;
```

Summary: Refresh OAuth2 provider tokens
Refresh the OAuth2 provider access token using a valid refresh token. Returns a new provider session with updated access token, refresh token (if rotated by provider), and expiration information. This endpoint allows maintaining long-lived access to provider APIs without requiring the user to re-authenticate.

This method may return different T based on the response code:

- 200: ProviderSession

##### Parameters

| Parameter  | Type                                                          |
| ---------- | ------------------------------------------------------------- |
| `provider` | [`SignInProvider`](#signinprovider)                           |
| `body`     | [`RefreshProviderTokenRequest`](#refreshprovidertokenrequest) |
| `options?` | `RequestInit`                                                 |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;[`ProviderSession`](#providersession)&gt;&gt;

#### refreshToken()

```ts
refreshToken(body: RefreshTokenRequest, options?: RequestInit): Promise<FetchResponse<Session>>;
```

Summary: Refresh access token
Generate a new JWT access token using a valid refresh token. The refresh token used will be revoked and a new one will be issued.

This method may return different T based on the response code:

- 200: Session

##### Parameters

| Parameter  | Type                                          |
| ---------- | --------------------------------------------- |
| `body`     | [`RefreshTokenRequest`](#refreshtokenrequest) |
| `options?` | `RequestInit`                                 |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;[`Session`](#session)&gt;&gt;

#### sendPasswordResetEmail()

```ts
sendPasswordResetEmail(body: UserPasswordResetRequest, options?: RequestInit): Promise<FetchResponse<"OK">>;
```

Summary: Request password reset
Request a password reset for a user account. An email with a verification link will be sent to the user's email address to complete the password reset process.

This method may return different T based on the response code:

- 200: OKResponse

##### Parameters

| Parameter  | Type                                                    |
| ---------- | ------------------------------------------------------- |
| `body`     | [`UserPasswordResetRequest`](#userpasswordresetrequest) |
| `options?` | `RequestInit`                                           |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;`"OK"`&gt;&gt;

#### sendVerificationEmail()

```ts
sendVerificationEmail(body: UserEmailSendVerificationEmailRequest, options?: RequestInit): Promise<FetchResponse<"OK">>;
```

Summary: Send verification email
Send an email verification link to the specified email address. Used to verify email addresses for new accounts or email changes.

This method may return different T based on the response code:

- 200: OKResponse

##### Parameters

| Parameter  | Type                                                                              |
| ---------- | --------------------------------------------------------------------------------- |
| `body`     | [`UserEmailSendVerificationEmailRequest`](#useremailsendverificationemailrequest) |
| `options?` | `RequestInit`                                                                     |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;`"OK"`&gt;&gt;

#### signInAnonymous()

```ts
signInAnonymous(body?: SignInAnonymousRequest, options?: RequestInit): Promise<FetchResponse<SessionPayload>>;
```

Summary: Sign in anonymously
Create an anonymous user session without providing credentials. Anonymous users can be converted to regular users later via the deanonymize endpoint.
This endpoint always creates a new user and is **not** gated by `AUTH_DISABLE_AUTO_SIGNUP`; it is controlled by `AUTH_DISABLE_SIGNUP` and `AUTH_ANONYMOUS_USERS_ENABLED`.

This method may return different T based on the response code:

- 200: SessionPayload

##### Parameters

| Parameter  | Type                                                |
| ---------- | --------------------------------------------------- |
| `body?`    | [`SignInAnonymousRequest`](#signinanonymousrequest) |
| `options?` | `RequestInit`                                       |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;[`SessionPayload`](#sessionpayload)&gt;&gt;

#### signInEmailPassword()

```ts
signInEmailPassword(body: SignInEmailPasswordRequest, options?: RequestInit): Promise<FetchResponse<SignInEmailPasswordResponse>>;
```

Summary: Sign in with email and password
Authenticate a user with their email and password. Returns a session object or MFA challenge if two-factor authentication is enabled.

This method may return different T based on the response code:

- 200: SignInEmailPasswordResponse

##### Parameters

| Parameter  | Type                                                        |
| ---------- | ----------------------------------------------------------- |
| `body`     | [`SignInEmailPasswordRequest`](#signinemailpasswordrequest) |
| `options?` | `RequestInit`                                               |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;[`SignInEmailPasswordResponse`](#signinemailpasswordresponse)&gt;&gt;

#### signInIdToken()

```ts
signInIdToken(body: SignInIdTokenRequest, options?: RequestInit): Promise<FetchResponse<SessionPayload>>;
```

Summary: Sign in with an ID token
Authenticate using an ID token from a supported OAuth provider (Apple or Google).
If the user doesn't exist and `AUTH_DISABLE_AUTO_SIGNUP` is not set, a new account will be created.
When `AUTH_DISABLE_AUTO_SIGNUP` is enabled, users must use the `/signup/idtoken` endpoint to register first.

This method may return different T based on the response code:

- 200: SessionPayload

##### Parameters

| Parameter  | Type                                            |
| ---------- | ----------------------------------------------- |
| `body`     | [`SignInIdTokenRequest`](#signinidtokenrequest) |
| `options?` | `RequestInit`                                   |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;[`SessionPayload`](#sessionpayload)&gt;&gt;

#### signInOidcIdToken()

```ts
signInOidcIdToken(
   provider: string,
   body: SignInOidcIdTokenRequest,
   options?: RequestInit
): Promise<FetchResponse<SessionPayload>>;
```

Summary: Sign In with a custom OIDC ID token
Authenticate a native application using an ID token issued to an allowed audience of the configured provider. A new custom-OIDC identity (one not already bound to a user by issuer and subject) requires an email claim in the ID token; otherwise authentication fails with oidc-email-required. Request the email scope and configure the provider to include email in the ID token. Existing issuer-bound identities can sign in without an email claim. Email alone never links a custom-OIDC identity to an existing account.

This method may return different T based on the response code:

- 200: SessionPayload

##### Parameters

| Parameter  | Type                                                    |
| ---------- | ------------------------------------------------------- |
| `provider` | `string`                                                |
| `body`     | [`SignInOidcIdTokenRequest`](#signinoidcidtokenrequest) |
| `options?` | `RequestInit`                                           |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;[`SessionPayload`](#sessionpayload)&gt;&gt;

#### signInOidcURL()

```ts
signInOidcURL(
   provider: string,
   params: SignInOidcParams,
   options?: RequestInit
): string;
```

Summary: Sign In with a custom OIDC provider
Start browser authentication with a named OIDC provider and a PKCE challenge for the Auth code exchange. A new custom-OIDC identity (one not already bound to a user by issuer and subject) requires an email claim to sign in or sign up; otherwise authentication fails with oidc-email-required. Request the email scope and ensure the provider returns email in the ID token or UserInfo. Existing issuer-bound identities can sign in without an email claim. Email alone never links a custom-OIDC identity to an existing account.

As this method is a redirect, it returns a URL string instead of a Promise

##### Parameters

| Parameter  | Type                                    |
| ---------- | --------------------------------------- |
| `provider` | `string`                                |
| `params`   | [`SignInOidcParams`](#signinoidcparams) |
| `options?` | `RequestInit`                           |

##### Returns

`string`

#### signInOTPEmail()

```ts
signInOTPEmail(body: SignInOTPEmailRequest, options?: RequestInit): Promise<FetchResponse<"OK">>;
```

Summary: Sign in with email OTP
Initiate email-based one-time password authentication. Sends an OTP to the specified email address.
If the user doesn't exist and `AUTH_DISABLE_AUTO_SIGNUP` is not set, a new account will be created with the provided options.
When `AUTH_DISABLE_AUTO_SIGNUP` is enabled, users must use the `/signup/otp/email` endpoint to register first.

This method may return different T based on the response code:

- 200: OKResponse

##### Parameters

| Parameter  | Type                                              |
| ---------- | ------------------------------------------------- |
| `body`     | [`SignInOTPEmailRequest`](#signinotpemailrequest) |
| `options?` | `RequestInit`                                     |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;`"OK"`&gt;&gt;

#### signInPasswordlessEmail()

```ts
signInPasswordlessEmail(body: SignInPasswordlessEmailRequest, options?: RequestInit): Promise<FetchResponse<"OK">>;
```

Summary: Sign in with magic link email
Initiate passwordless authentication by sending a magic link to the user's email.
If the user doesn't exist and `AUTH_DISABLE_AUTO_SIGNUP` is not set, a new account will be created with the provided options.
When `AUTH_DISABLE_AUTO_SIGNUP` is enabled, users must use the `/signup/passwordless/email` endpoint to register first.

This method may return different T based on the response code:

- 200: OKResponse

##### Parameters

| Parameter  | Type                                                                |
| ---------- | ------------------------------------------------------------------- |
| `body`     | [`SignInPasswordlessEmailRequest`](#signinpasswordlessemailrequest) |
| `options?` | `RequestInit`                                                       |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;`"OK"`&gt;&gt;

#### signInPasswordlessSms()

```ts
signInPasswordlessSms(body: SignInPasswordlessSmsRequest, options?: RequestInit): Promise<FetchResponse<"OK">>;
```

Summary: Sign in with SMS OTP
Initiate passwordless authentication by sending a one-time password to the user's phone number.
If the user doesn't exist and `AUTH_DISABLE_AUTO_SIGNUP` is not set, a new account will be created with the provided options.
When `AUTH_DISABLE_AUTO_SIGNUP` is enabled, users must use the `/signup/passwordless/sms` endpoint to register first.

This method may return different T based on the response code:

- 200: OKResponse

##### Parameters

| Parameter  | Type                                                            |
| ---------- | --------------------------------------------------------------- |
| `body`     | [`SignInPasswordlessSmsRequest`](#signinpasswordlesssmsrequest) |
| `options?` | `RequestInit`                                                   |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;`"OK"`&gt;&gt;

#### signInPAT()

```ts
signInPAT(body: SignInPATRequest, options?: RequestInit): Promise<FetchResponse<SessionPayload>>;
```

Summary: Sign in with Personal Access Token (PAT)
Authenticate using a Personal Access Token. PATs are long-lived tokens that can be used for programmatic access to the API.

This method may return different T based on the response code:

- 200: SessionPayload

##### Parameters

| Parameter  | Type                                    |
| ---------- | --------------------------------------- |
| `body`     | [`SignInPATRequest`](#signinpatrequest) |
| `options?` | `RequestInit`                           |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;[`SessionPayload`](#sessionpayload)&gt;&gt;

#### signInProviderURL()

```ts
signInProviderURL(
   provider: SignInProvider,
   params?: SignInProviderParams,
   options?: RequestInit
): string;
```

Summary: Sign in with an OAuth2 provider
Initiate OAuth2 authentication flow with a social provider. Redirects the user to the provider's authorization page.
If the user doesn't exist and `AUTH_DISABLE_AUTO_SIGNUP` is not set, a new account will be created upon callback.
When `AUTH_DISABLE_AUTO_SIGNUP` is enabled, users must use the `/signup/provider/{provider}` endpoint to register first.

As this method is a redirect, it returns a URL string instead of a Promise

##### Parameters

| Parameter  | Type                                            |
| ---------- | ----------------------------------------------- |
| `provider` | [`SignInProvider`](#signinprovider)             |
| `params?`  | [`SignInProviderParams`](#signinproviderparams) |
| `options?` | `RequestInit`                                   |

##### Returns

`string`

#### signInWebauthn()

```ts
signInWebauthn(body?: SignInWebauthnRequest, options?: RequestInit): Promise<FetchResponse<PublicKeyCredentialRequestOptions>>;
```

Summary: Sign in with Webauthn
Initiate a Webauthn sign-in process by sending a challenge to the user's device. The user must have previously registered a Webauthn credential.

This method may return different T based on the response code:

- 200: PublicKeyCredentialRequestOptions

##### Parameters

| Parameter  | Type                                              |
| ---------- | ------------------------------------------------- |
| `body?`    | [`SignInWebauthnRequest`](#signinwebauthnrequest) |
| `options?` | `RequestInit`                                     |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;[`PublicKeyCredentialRequestOptions`](#publickeycredentialrequestoptions)&gt;&gt;

#### signOut()

```ts
signOut(body: SignOutRequest, options?: RequestInit): Promise<FetchResponse<"OK">>;
```

Summary: Sign out
End the current user session by invalidating refresh tokens. Optionally sign out from all devices.

This method may return different T based on the response code:

- 200: OKResponse

##### Parameters

| Parameter  | Type                                |
| ---------- | ----------------------------------- |
| `body`     | [`SignOutRequest`](#signoutrequest) |
| `options?` | `RequestInit`                       |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;`"OK"`&gt;&gt;

#### signUpEmailPassword()

```ts
signUpEmailPassword(body: SignUpEmailPasswordRequest, options?: RequestInit): Promise<FetchResponse<SessionPayload>>;
```

Summary: Sign up with email and password
Register a new user account with email and password. Returns a session if email verification is not required, otherwise returns null session.

This method may return different T based on the response code:

- 200: SessionPayload

##### Parameters

| Parameter  | Type                                                        |
| ---------- | ----------------------------------------------------------- |
| `body`     | [`SignUpEmailPasswordRequest`](#signupemailpasswordrequest) |
| `options?` | `RequestInit`                                               |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;[`SessionPayload`](#sessionpayload)&gt;&gt;

#### signUpIdToken()

```ts
signUpIdToken(body: SignUpIdTokenRequest, options?: RequestInit): Promise<FetchResponse<SessionPayload>>;
```

Summary: Sign up with ID token
Register a new user account using an ID token from Apple or Google.
Use this endpoint to explicitly register a new account. When `AUTH_DISABLE_AUTO_SIGNUP` is enabled, this is the only way to register through this method.
If the user already exists, a `user-already-exists` error is returned.

This method may return different T based on the response code:

- 200: SessionPayload

##### Parameters

| Parameter  | Type                                            |
| ---------- | ----------------------------------------------- |
| `body`     | [`SignUpIdTokenRequest`](#signupidtokenrequest) |
| `options?` | `RequestInit`                                   |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;[`SessionPayload`](#sessionpayload)&gt;&gt;

#### signUpOidcIdToken()

```ts
signUpOidcIdToken(
   provider: string,
   body: SignUpOidcIdTokenRequest,
   options?: RequestInit
): Promise<FetchResponse<SessionPayload>>;
```

Summary: Sign Up with a custom OIDC ID token
Register a new account using an ID token issued to an allowed audience of the configured provider. If the issuer and subject already identify a user, signup does not issue a session. Auth returns HTTP 409 (`user-already-exists`), or HTTP 400 (`invalid-request`) when `AUTH_CONCEAL_ERRORS` is enabled. Returning users can use `POST /signin/oidc/{provider}/idtoken` without an email claim. A new identity requires an email claim in the ID token; request the email scope and configure the provider to include it. Without the claim, signup fails with `oidc-email-required`. Email alone never links an identity to an existing account.

This method may return different T based on the response code:

- 200: SessionPayload

##### Parameters

| Parameter  | Type                                                    |
| ---------- | ------------------------------------------------------- |
| `provider` | `string`                                                |
| `body`     | [`SignUpOidcIdTokenRequest`](#signupoidcidtokenrequest) |
| `options?` | `RequestInit`                                           |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;[`SessionPayload`](#sessionpayload)&gt;&gt;

#### signUpOidcURL()

```ts
signUpOidcURL(
   provider: string,
   params: SignUpOidcParams,
   options?: RequestInit
): string;
```

Summary: Sign Up with a custom OIDC provider
Register a new account through the configured OIDC provider using a PKCE challenge for the Auth code exchange. If the issuer and subject already identify a user, the callback redirects without an authorization code. The redirect error is `user-already-exists`, or `invalid-request` when `AUTH_CONCEAL_ERRORS` is enabled. Returning users should use `GET /signin/oidc/{provider}` instead. A new identity requires an email claim in the ID token or UserInfo; request the email scope. Without the claim, signup fails with `oidc-email-required`. Email alone never links an identity to an existing account.

As this method is a redirect, it returns a URL string instead of a Promise

##### Parameters

| Parameter  | Type                                    |
| ---------- | --------------------------------------- |
| `provider` | `string`                                |
| `params`   | [`SignUpOidcParams`](#signupoidcparams) |
| `options?` | `RequestInit`                           |

##### Returns

`string`

#### signUpOTPEmail()

```ts
signUpOTPEmail(body: SignUpOTPEmailRequest, options?: RequestInit): Promise<FetchResponse<"OK">>;
```

Summary: Sign up with email OTP
Register a new user account using email OTP authentication. Sends a one-time password to the specified email address.
Use this endpoint to explicitly register a new account. When `AUTH_DISABLE_AUTO_SIGNUP` is enabled, this is the only way to register through this method.

This method may return different T based on the response code:

- 200: OKResponse

##### Parameters

| Parameter  | Type                                              |
| ---------- | ------------------------------------------------- |
| `body`     | [`SignUpOTPEmailRequest`](#signupotpemailrequest) |
| `options?` | `RequestInit`                                     |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;`"OK"`&gt;&gt;

#### signUpPasswordlessEmail()

```ts
signUpPasswordlessEmail(body: SignUpPasswordlessEmailRequest, options?: RequestInit): Promise<FetchResponse<"OK">>;
```

Summary: Sign up with magic link email
Register a new user account using passwordless email authentication. Sends a magic link to the specified email address for verification.
Use this endpoint to explicitly register a new account. When `AUTH_DISABLE_AUTO_SIGNUP` is enabled, this is the only way to register through this method.

This method may return different T based on the response code:

- 200: OKResponse

##### Parameters

| Parameter  | Type                                                                |
| ---------- | ------------------------------------------------------------------- |
| `body`     | [`SignUpPasswordlessEmailRequest`](#signuppasswordlessemailrequest) |
| `options?` | `RequestInit`                                                       |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;`"OK"`&gt;&gt;

#### signUpPasswordlessSms()

```ts
signUpPasswordlessSms(body: SignUpPasswordlessSmsRequest, options?: RequestInit): Promise<FetchResponse<"OK">>;
```

Summary: Sign up with SMS OTP
Register a new user account using SMS OTP authentication. Sends a one-time password to the specified phone number.
Use this endpoint to explicitly register a new account. When `AUTH_DISABLE_AUTO_SIGNUP` is enabled, this is the only way to register through this method.

This method may return different T based on the response code:

- 200: OKResponse

##### Parameters

| Parameter  | Type                                                            |
| ---------- | --------------------------------------------------------------- |
| `body`     | [`SignUpPasswordlessSmsRequest`](#signuppasswordlesssmsrequest) |
| `options?` | `RequestInit`                                                   |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;`"OK"`&gt;&gt;

#### signUpProviderURL()

```ts
signUpProviderURL(
   provider: SignInProvider,
   params?: SignUpProviderParams,
   options?: RequestInit
): string;
```

Summary: Sign up with OAuth provider
Initiate OAuth signup flow with the specified provider. Redirects to the provider's authorization page.
Use this endpoint to explicitly register a new account. When `AUTH_DISABLE_AUTO_SIGNUP` is enabled, this is the only way to register through this method.
If the user already exists at callback time, they are redirected with `error=user-already-exists`.

As this method is a redirect, it returns a URL string instead of a Promise

##### Parameters

| Parameter  | Type                                            |
| ---------- | ----------------------------------------------- |
| `provider` | [`SignInProvider`](#signinprovider)             |
| `params?`  | [`SignUpProviderParams`](#signupproviderparams) |
| `options?` | `RequestInit`                                   |

##### Returns

`string`

#### signUpWebauthn()

```ts
signUpWebauthn(body: SignUpWebauthnRequest, options?: RequestInit): Promise<FetchResponse<PublicKeyCredentialCreationOptions>>;
```

Summary: Sign up with Webauthn
Initiate a Webauthn sign-up process by sending a challenge to the user's device. The user must not have an existing account.

This method may return different T based on the response code:

- 200: PublicKeyCredentialCreationOptions

##### Parameters

| Parameter  | Type                                              |
| ---------- | ------------------------------------------------- |
| `body`     | [`SignUpWebauthnRequest`](#signupwebauthnrequest) |
| `options?` | `RequestInit`                                     |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;[`PublicKeyCredentialCreationOptions`](#publickeycredentialcreationoptions)&gt;&gt;

#### tokenExchange()

```ts
tokenExchange(body: TokenExchangeRequest, options?: RequestInit): Promise<FetchResponse<SessionPayload>>;
```

Summary: Exchange authorization code for session
Exchange an authorization code (obtained via PKCE flow) together with the original code_verifier for a session containing access and refresh tokens.

This method may return different T based on the response code:

- 200: SessionPayload

##### Parameters

| Parameter  | Type                                            |
| ---------- | ----------------------------------------------- |
| `body`     | [`TokenExchangeRequest`](#tokenexchangerequest) |
| `options?` | `RequestInit`                                   |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;[`SessionPayload`](#sessionpayload)&gt;&gt;

#### verifyAddSecurityKey()

```ts
verifyAddSecurityKey(body: VerifyAddSecurityKeyRequest, options?: RequestInit): Promise<FetchResponse<VerifyAddSecurityKeyResponse>>;
```

Summary: Verify adding of a new webauthn security key
Complete the process of adding a new WebAuthn security key by verifying the authenticator response. Requires elevated permissions.

This method may return different T based on the response code:

- 200: VerifyAddSecurityKeyResponse

##### Parameters

| Parameter  | Type                                                          |
| ---------- | ------------------------------------------------------------- |
| `body`     | [`VerifyAddSecurityKeyRequest`](#verifyaddsecuritykeyrequest) |
| `options?` | `RequestInit`                                                 |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;[`VerifyAddSecurityKeyResponse`](#verifyaddsecuritykeyresponse)&gt;&gt;

#### verifyChangeUserMfa()

```ts
verifyChangeUserMfa(body: UserMfaRequest, options?: RequestInit): Promise<FetchResponse<"OK">>;
```

Summary: Manage multi-factor authentication
Activate or deactivate multi-factor authentication for the authenticated user

This method may return different T based on the response code:

- 200: OKResponse

##### Parameters

| Parameter  | Type                                |
| ---------- | ----------------------------------- |
| `body`     | [`UserMfaRequest`](#usermfarequest) |
| `options?` | `RequestInit`                       |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;`"OK"`&gt;&gt;

#### verifyChangeUserPhoneNumber()

```ts
verifyChangeUserPhoneNumber(body: UserPhoneNumberChangeVerifyRequest, options?: RequestInit): Promise<FetchResponse<"OK">>;
```

Summary: Verify phone number change
Complete a previously-requested phone number change by submitting the OTP that was
sent via SMS. On success the staged phone number becomes the user's verified phone
number. Requires elevated permissions.

This method may return different T based on the response code:

- 200: OKResponse

##### Parameters

| Parameter  | Type                                                                        |
| ---------- | --------------------------------------------------------------------------- |
| `body`     | [`UserPhoneNumberChangeVerifyRequest`](#userphonenumberchangeverifyrequest) |
| `options?` | `RequestInit`                                                               |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;`"OK"`&gt;&gt;

#### verifyElevateOTPEmail()

```ts
verifyElevateOTPEmail(body: ElevateOTPEmailVerifyRequest, options?: RequestInit): Promise<FetchResponse<SessionPayload>>;
```

Summary: Elevate access for an already signed in user using a one-time password sent by email
Verify a one-time password sent by email to elevate the permissions of an already signed in user

This method may return different T based on the response code:

- 200: SessionPayload

##### Parameters

| Parameter  | Type                                                            |
| ---------- | --------------------------------------------------------------- |
| `body`     | [`ElevateOTPEmailVerifyRequest`](#elevateotpemailverifyrequest) |
| `options?` | `RequestInit`                                                   |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;[`SessionPayload`](#sessionpayload)&gt;&gt;

#### verifyElevateOTPSms()

```ts
verifyElevateOTPSms(body: ElevateOTPSmsVerifyRequest, options?: RequestInit): Promise<FetchResponse<SessionPayload>>;
```

Summary: Elevate access for an already signed in user using a one-time password sent by SMS
Verify a one-time password sent by SMS to elevate the permissions of an already signed in user

This method may return different T based on the response code:

- 200: SessionPayload

##### Parameters

| Parameter  | Type                                                        |
| ---------- | ----------------------------------------------------------- |
| `body`     | [`ElevateOTPSmsVerifyRequest`](#elevateotpsmsverifyrequest) |
| `options?` | `RequestInit`                                               |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;[`SessionPayload`](#sessionpayload)&gt;&gt;

#### verifyElevateWebauthn()

```ts
verifyElevateWebauthn(body: SignInWebauthnVerifyRequest, options?: RequestInit): Promise<FetchResponse<SessionPayload>>;
```

Summary: Verify FIDO2 Webauthn authentication using public-key cryptography for elevation
Complete Webauthn elevation by verifying the authentication response

This method may return different T based on the response code:

- 200: SessionPayload

##### Parameters

| Parameter  | Type                                                          |
| ---------- | ------------------------------------------------------------- |
| `body`     | [`SignInWebauthnVerifyRequest`](#signinwebauthnverifyrequest) |
| `options?` | `RequestInit`                                                 |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;[`SessionPayload`](#sessionpayload)&gt;&gt;

#### verifySignInMfaTotp()

```ts
verifySignInMfaTotp(body: SignInMfaTotpRequest, options?: RequestInit): Promise<FetchResponse<SessionPayload>>;
```

Summary: Verify TOTP for MFA
Complete the multi-factor authentication by verifying a Time-based One-Time Password (TOTP). Returns a session if validation is successful.

This method may return different T based on the response code:

- 200: SessionPayload

##### Parameters

| Parameter  | Type                                            |
| ---------- | ----------------------------------------------- |
| `body`     | [`SignInMfaTotpRequest`](#signinmfatotprequest) |
| `options?` | `RequestInit`                                   |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;[`SessionPayload`](#sessionpayload)&gt;&gt;

#### verifySignInOTPEmail()

```ts
verifySignInOTPEmail(body: SignInOTPEmailVerifyRequest, options?: RequestInit): Promise<FetchResponse<SignInOTPEmailVerifyResponse>>;
```

Summary: Verify email OTP
Complete email OTP authentication by verifying the one-time password. Returns a session if validation is successful.

This method may return different T based on the response code:

- 200: SignInOTPEmailVerifyResponse

##### Parameters

| Parameter  | Type                                                          |
| ---------- | ------------------------------------------------------------- |
| `body`     | [`SignInOTPEmailVerifyRequest`](#signinotpemailverifyrequest) |
| `options?` | `RequestInit`                                                 |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;[`SignInOTPEmailVerifyResponse`](#signinotpemailverifyresponse)&gt;&gt;

#### verifySignInPasswordlessSms()

```ts
verifySignInPasswordlessSms(body: SignInPasswordlessSmsOtpRequest, options?: RequestInit): Promise<FetchResponse<SignInPasswordlessSmsOtpResponse>>;
```

Summary: Verify SMS OTP and complete authentication
Complete passwordless SMS authentication by verifying the one-time password and returning a session.

This method may return different T based on the response code:

- 200: SignInPasswordlessSmsOtpResponse

##### Parameters

| Parameter  | Type                                                                  |
| ---------- | --------------------------------------------------------------------- |
| `body`     | [`SignInPasswordlessSmsOtpRequest`](#signinpasswordlesssmsotprequest) |
| `options?` | `RequestInit`                                                         |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;[`SignInPasswordlessSmsOtpResponse`](#signinpasswordlesssmsotpresponse)&gt;&gt;

#### verifySignInWebauthn()

```ts
verifySignInWebauthn(body: SignInWebauthnVerifyRequest, options?: RequestInit): Promise<FetchResponse<SessionPayload>>;
```

Summary: Verify Webauthn sign-in
Complete the Webauthn sign-in process by verifying the response from the user's device. Returns a session if validation is successful.

This method may return different T based on the response code:

- 200: SessionPayload

##### Parameters

| Parameter  | Type                                                          |
| ---------- | ------------------------------------------------------------- |
| `body`     | [`SignInWebauthnVerifyRequest`](#signinwebauthnverifyrequest) |
| `options?` | `RequestInit`                                                 |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;[`SessionPayload`](#sessionpayload)&gt;&gt;

#### verifySignUpWebauthn()

```ts
verifySignUpWebauthn(body: SignUpWebauthnVerifyRequest, options?: RequestInit): Promise<FetchResponse<SessionPayload>>;
```

Summary: Verify Webauthn sign-up
Complete the Webauthn sign-up process by verifying the response from the user's device. Returns a session if validation is successful.

This method may return different T based on the response code:

- 200: SessionPayload

##### Parameters

| Parameter  | Type                                                          |
| ---------- | ------------------------------------------------------------- |
| `body`     | [`SignUpWebauthnVerifyRequest`](#signupwebauthnverifyrequest) |
| `options?` | `RequestInit`                                                 |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;[`SessionPayload`](#sessionpayload)&gt;&gt;

#### verifyTicketURL()

```ts
verifyTicketURL(params?: VerifyTicketParams, options?: RequestInit): string;
```

Summary: Verify email and authentication tickets
Verify tickets created by email verification, magic link authentication, or password reset processes. Redirects the user to the appropriate destination upon successful verification.

As this method is a redirect, it returns a URL string instead of a Promise

##### Parameters

| Parameter  | Type                                        |
| ---------- | ------------------------------------------- |
| `params?`  | [`VerifyTicketParams`](#verifyticketparams) |
| `options?` | `RequestInit`                               |

##### Returns

`string`

#### verifyToken()

```ts
verifyToken(body?: VerifyTokenRequest, options?: RequestInit): Promise<FetchResponse<string>>;
```

Summary: Verify JWT token
Verify the validity of a session access token issued on sign-in. If no request body is provided, the Authorization header will be used for verification. Access tokens and ID tokens issued by the OAuth2 provider are rejected; verify OAuth2 access tokens with /oauth2/introspect instead.

This method may return different T based on the response code:

- 200: string

##### Parameters

| Parameter  | Type                                        |
| ---------- | ------------------------------------------- |
| `body?`    | [`VerifyTokenRequest`](#verifytokenrequest) |
| `options?` | `RequestInit`                               |

##### Returns

`Promise`&lt;[`FetchResponse`](./fetch#fetchresponse)&lt;`string`&gt;&gt;

---

## CompleteLinkOidcRequest

Proof for linking a verified custom OIDC identity

### Properties

#### code

```ts
code: string;
```

(`string`) - The one-time link code from the application's callback URL

- MinLength - 1
- MaxLength - 8192

#### codeVerifier

```ts
codeVerifier: string;
```

(`string`) - The original PKCE verifier kept by the application

- Pattern - ^[A-Za-z0-9._~-]{43,128}$

---

## CreatePATRequest

### Properties

#### expiresAt

```ts
expiresAt: string;
```

(`string`) - Expiration date of the PAT

- Format - date-time

#### metadata?

```ts
metadata?: Record<string, unknown>;
```

Example - `{"name":"my-pat","used-by":"my-app-cli"}`

---

## CreatePATResponse

### Properties

#### id

```ts
id: string;
```

(`string`) - ID of the PAT

- Example - `"2c35b6f3-c4b9-48e3-978a-d4d0f1d42e24"`
- Pattern - \b[0-9a-f]{8}\b-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-\b[0-9a-f]{12}\b

#### personalAccessToken

```ts
personalAccessToken: string;
```

(`string`) - PAT

- Example - `"2c35b6f3-c4b9-48e3-978a-d4d0f1d42e24"`
- Pattern - \b[0-9a-f]{8}\b-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-\b[0-9a-f]{12}\b

---

## CredentialAssertionResponse

### Properties

#### authenticatorAttachment?

```ts
authenticatorAttachment?: string;
```

The authenticator attachment

#### clientExtensionResults?

```ts
clientExtensionResults?: AuthenticationExtensionsClientOutputs;
```

Map of extension outputs from the client

#### id

```ts
id: string;
```

(`string`) - The credential's identifier

#### rawId

```ts
rawId: string;
```

(`string`) - Base64url-encoded binary data

- Format - byte

#### response

```ts
response: AuthenticatorAssertionResponse;
```

(`AuthenticatorAssertionResponse`) -

#### type

```ts
type: string;
```

(`string`) - The credential type represented by this object

---

## CredentialCreationResponse

### Properties

#### authenticatorAttachment?

```ts
authenticatorAttachment?: string;
```

The authenticator attachment

#### clientExtensionResults?

```ts
clientExtensionResults?: AuthenticationExtensionsClientOutputs;
```

Map of extension outputs from the client

#### id

```ts
id: string;
```

(`string`) - The credential's identifier

#### rawId

```ts
rawId: string;
```

(`string`) - Base64url-encoded binary data

- Format - byte

#### response

```ts
response: AuthenticatorAttestationResponse;
```

(`AuthenticatorAttestationResponse`) -

#### type

```ts
type: string;
```

(`string`) - The credential type represented by this object

---

## CredentialParameter

### Properties

#### alg

```ts
alg: number;
```

(`number`) - The cryptographic algorithm identifier

#### type

```ts
type: "public-key";
```

(`CredentialType`) - The valid credential types

---

## CredentialPropertiesOutput

Credential properties extension output

### Properties

#### rk?

```ts
rk?: boolean;
```

Indicates if the credential is a resident key

---

## ElevateOTPEmailVerifyRequest

### Properties

#### otp

```ts
otp: string;
```

(`string`) - One time password

---

## ElevateOTPSmsVerifyRequest

### Properties

#### otp

```ts
otp: string;
```

(`string`) - One time password

---

## ElevateTotpRequest

### Properties

#### otp

```ts
otp: string;
```

(`string`) - One time password

---

## ElevationMethodsResponse

Elevation status of the user

### Properties

#### elevationRequired

```ts
elevationRequired: boolean;
```

(`boolean`) - Whether protected endpoints require an elevated session. When true and no methods are available, the user must set up a second factor first

- Example - `true`

#### methods

```ts
methods: ElevationMethod[];
```

(`ElevationMethod[]`) - Methods the user can use to elevate their session

- Example - `["webauthn","totp"]`

#### sessionElevated

```ts
sessionElevated: boolean;
```

(`boolean`) - Whether the bearer token has an elevated claim matching its subject

- Example - `false`

---

## ErrorResponse

Standardized error response

### Properties

#### error

```ts
error: ErrorResponseError;
```

(`ErrorResponseError`) - Error code identifying the specific application error

#### message

```ts
message: string;
```

(`string`) - Human-friendly error message

- Example - `"Invalid email format"`

#### status

```ts
status: number;
```

(`number`) - HTTP status error code

- Example - `400`

---

## GetVersionResponse200

### Properties

#### version

```ts
version: string;
```

(`string`) - The version of the authentication service

- Example - `"1.2.3"`

---

## JWK

JSON Web Key for JWT verification

### Properties

#### alg

```ts
alg: string;
```

(`string`) - Algorithm used with this key

- Example - `"RS256"`

#### e

```ts
e: string;
```

(`string`) - RSA public exponent

- Example - `"AQAB"`

#### kid

```ts
kid: string;
```

(`string`) - Key ID

- Example - `"key-id-1"`

#### kty

```ts
kty: string;
```

(`string`) - Key type

- Example - `"RSA"`

#### n

```ts
n: string;
```

(`string`) - RSA modulus

- Example - `"abcd1234..."`

#### use

```ts
use: string;
```

(`string`) - Key usage

- Example - `"sig"`

---

## JWKSet

JSON Web Key Set for verifying JWT signatures

### Properties

#### keys

```ts
keys: JWK[];
```

(`JWK[]`) - Array of public keys

---

## LinkIdTokenRequest

### Properties

#### idToken

```ts
idToken: string;
```

(`string`) - Apple ID token

#### nonce?

```ts
nonce?: string;
```

Nonce used during sign in process

#### provider

```ts
provider: IdTokenProvider;
```

(`IdTokenProvider`) -

---

## LinkOidcRequest

PKCE challenge and application redirect options for linking

### Properties

#### codeChallenge

```ts
codeChallenge: string;
```

(`string`) - Base64url-encoded S256 challenge derived from the application's PKCE verifier

- Example - `"E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"`
- Pattern - ^[A-Za-z0-9_-]{43}$

#### redirectTo?

```ts
redirectTo?: string;
```

Allowed application URL to return to after linking
MaxLength - 512

#### state?

```ts
state?: string;
```

Application state to include in the callback redirect
MaxLength - 256

---

## LinkOidcResponse

Authorization URL for linking a custom OIDC identity

### Properties

#### redirectUrl

```ts
redirectUrl: string;
```

(`string`) - The identity provider's authorization URL

- Format - uri

---

## MFAChallengePayload

Challenge payload for multi-factor authentication

### Properties

#### ticket

```ts
ticket: string;
```

(`string`) - Ticket to use when completing the MFA challenge

- Example - `"mfaTotp:abc123def456"`

---

## Oauth2AuthorizeParams

Parameters for the oauth2Authorize method.

### Properties

#### client\_id

```ts
client_id: string;
```

(string) - The OAuth2 client identifier (RFC 6749 Section 2.2).

#### code\_challenge?

```ts
code_challenge?: string;
```

PKCE code challenge derived from the code verifier (RFC 7636 Section 4.2).

#### code\_challenge\_method?

```ts
code_challenge_method?: "S256";
```

Only S256 is supported. The plain method is not allowed.

#### nonce?

```ts
nonce?: string;
```

String value used to associate a client session with an ID token (OpenID Connect Core Section 3.1.2.1).

#### prompt?

```ts
prompt?: string;
```

Space-delimited list of prompts to present to the user (OpenID Connect Core Section 3.1.2.1).

#### redirect\_uri

```ts
redirect_uri: string;
```

(string) - The URI to redirect the user-agent to after authorization (RFC 6749 Section 3.1.2).

#### resource?

```ts
resource?: string;
```

Resource indicator for the target service (RFC 8707).

#### response\_type

```ts
response_type: string;
```

(string) - The authorization response type. Only 'code' is supported (RFC 6749 Section 3.1.1).

#### scope?

```ts
scope?: string;
```

Space-delimited list of requested scopes (RFC 6749 Section 3.3).

#### state?

```ts
state?: string;
```

Opaque value used to maintain state between the request and callback (RFC 6749 Section 4.1.1).

---

## Oauth2AuthorizePostBody

### Properties

#### client\_id

```ts
client_id: string;
```

(`string`) -

#### code\_challenge?

```ts
code_challenge?: string;
```

#### code\_challenge\_method?

```ts
code_challenge_method?: string;
```

Only S256 is supported. The plain method is not allowed.

#### nonce?

```ts
nonce?: string;
```

#### prompt?

```ts
prompt?: string;
```

#### redirect\_uri

```ts
redirect_uri: string;
```

(`string`) -

#### resource?

```ts
resource?: string;
```

#### response\_type

```ts
response_type: string;
```

(`string`) -

#### scope?

```ts
scope?: string;
```

#### state?

```ts
state?: string;
```

---

## OAuth2DiscoveryResponse

### Properties

#### authorization\_endpoint

```ts
authorization_endpoint: string;
```

(`string`) -

#### authorization\_response\_iss\_parameter\_supported?

```ts
authorization_response_iss_parameter_supported?: boolean;
```

#### claims\_supported?

```ts
claims_supported?: string[];
```

#### client\_id\_metadata\_document\_supported?

```ts
client_id_metadata_document_supported?: boolean;
```

#### code\_challenge\_methods\_supported?

```ts
code_challenge_methods_supported?: string[];
```

#### grant\_types\_supported?

```ts
grant_types_supported?: string[];
```

#### id\_token\_signing\_alg\_values\_supported?

```ts
id_token_signing_alg_values_supported?: string[];
```

#### introspection\_endpoint?

```ts
introspection_endpoint?: string;
```

#### issuer

```ts
issuer: string;
```

(`string`) -

#### jwks\_uri

```ts
jwks_uri: string;
```

(`string`) -

#### request\_parameter\_supported?

```ts
request_parameter_supported?: boolean;
```

#### response\_types\_supported

```ts
response_types_supported: string[];
```

(`string[]`) -

#### revocation\_endpoint?

```ts
revocation_endpoint?: string;
```

#### scopes\_supported?

```ts
scopes_supported?: string[];
```

#### subject\_types\_supported?

```ts
subject_types_supported?: string[];
```

#### token\_endpoint

```ts
token_endpoint: string;
```

(`string`) -

#### token\_endpoint\_auth\_methods\_supported?

```ts
token_endpoint_auth_methods_supported?: string[];
```

#### userinfo\_endpoint?

```ts
userinfo_endpoint?: string;
```

---

## OAuth2ErrorResponse

### Properties

#### error

```ts
error: string;
```

(`string`) - OAuth2 error code

#### error\_description?

```ts
error_description?: string;
```

Human-readable error description

---

## OAuth2IntrospectRequest

### Properties

#### client\_id?

```ts
client_id?: string;
```

#### client\_secret?

```ts
client_secret?: string;
```

#### token

```ts
token: string;
```

(`string`) -

#### token\_type\_hint?

```ts
token_type_hint?: OAuth2IntrospectRequestToken_type_hint;
```

---

## OAuth2IntrospectResponse

### Properties

#### active

```ts
active: boolean;
```

(`boolean`) -

#### aud?

```ts
aud?: string[];
```

Audiences of an active access token, when present in the token.

#### client\_id?

```ts
client_id?: string;
```

#### exp?

```ts
exp?: number;
```

#### iat?

```ts
iat?: number;
```

#### iss?

```ts
iss?: string;
```

#### jti?

```ts
jti?: string;
```

Unique identifier of an active access token, when present in the token.

#### scope?

```ts
scope?: string;
```

#### sid?

```ts
sid?: string;
```

Nhost extension identifying the session backing an active access or refresh token.

#### sub?

```ts
sub?: string;
```

#### token\_type?

```ts
token_type?: string;
```

---

## OAuth2JWKSResponse

### Properties

#### keys

```ts
keys: JWK[];
```

(`JWK[]`) -

---

## OAuth2LoginCompleteResponse

### Properties

#### redirectUri

```ts
redirectUri: string;
```

(`string`) -

- Format - uri

---

## Oauth2LoginGetParams

Parameters for the oauth2LoginGet method.

### Properties

#### request\_id

```ts
request_id: string;
```

(string) - The pending authorization request identifier.

---

## OAuth2LoginRequest

### Properties

#### requestId

```ts
requestId: string;
```

(`string`) -

- Format - uuid

#### scopes?

```ts
scopes?: string[];
```

Scopes to grant. Omit to grant all requested scopes. When provided, must be a non-empty subset of the requested scopes, with each scope listed once. Granted scopes keep their original request order. Empty selections, duplicate scopes and scopes not requested return invalid-request. Null or non-string values return schema-validation-error.

---

## OAuth2LoginResponse

### Properties

#### clientId

```ts
clientId: string;
```

(`string`) -

#### issuer

```ts
issuer: string;
```

(`string`) - The OAuth2 issuer, matching the issuer in the discovery document.

#### redirectUri

```ts
redirectUri: string;
```

(`string`) -

#### requestId

```ts
requestId: string;
```

(`string`) -

- Format - uuid

#### scopes

```ts
scopes: string[];
```

(`string[]`) -

#### state?

```ts
state?: string;
```

The non-empty state value from the authorization request, when provided.

---

## OAuth2RevokeRequest

### Properties

#### client\_id?

```ts
client_id?: string;
```

#### client\_secret?

```ts
client_secret?: string;
```

#### token

```ts
token: string;
```

(`string`) -

#### token\_type\_hint?

```ts
token_type_hint?: OAuth2RevokeRequestToken_type_hint;
```

---

## OAuth2TokenRequest

### Properties

#### client\_id?

```ts
client_id?: string;
```

#### client\_secret?

```ts
client_secret?: string;
```

#### code?

```ts
code?: string;
```

#### code\_verifier?

```ts
code_verifier?: string;
```

#### grant\_type

```ts
grant_type: OAuth2TokenRequestGrant_type;
```

(`OAuth2TokenRequestGrant_type`) -

#### redirect\_uri?

```ts
redirect_uri?: string;
```

#### refresh\_token?

```ts
refresh_token?: string;
```

#### resource?

```ts
resource?: string;
```

---

## OAuth2TokenResponse

### Properties

#### access\_token

```ts
access_token: string;
```

(`string`) -

#### expires\_in

```ts
expires_in: number;
```

(`number`) -

#### id\_token?

```ts
id_token?: string;
```

#### refresh\_token?

```ts
refresh_token?: string;
```

#### scope?

```ts
scope?: string;
```

#### token\_type

```ts
token_type: string;
```

(`string`) -

---

## OAuth2UserinfoResponse

### Properties

#### email?

```ts
email?: string;
```

#### email\_verified?

```ts
email_verified?: boolean;
```

#### locale?

```ts
locale?: string;
```

#### name?

```ts
name?: string;
```

#### phone\_number?

```ts
phone_number?: string;
```

#### phone\_number\_verified?

```ts
phone_number_verified?: boolean;
```

#### picture?

```ts
picture?: string;
```

#### sub

```ts
sub: string;
```

(`string`) -

---

## OptionsRedirectTo

### Properties

#### redirectTo?

```ts
redirectTo?: string;
```

Example - `"https://my-app.com/catch-redirection"`
Format - uri

---

## ProviderSession

OAuth2 provider session containing access and refresh tokens

### Properties

#### accessToken

```ts
accessToken: string;
```

(`string`) - OAuth2 provider access token for API calls

- Example - `"ya29.a0AfH6SMBx..."`

#### expiresAt

```ts
expiresAt: string;
```

(`string`) - Timestamp when the access token expires

- Example - `"2024-12-31T23:59:59Z"`
- Format - date-time

#### expiresIn

```ts
expiresIn: number;
```

(`number`) - Number of seconds until the access token expires

- Example - `3599`

#### refreshToken?

```ts
refreshToken?: string;
```

OAuth2 provider refresh token for obtaining new access tokens (if provided by the provider)
Example - `"1//0gK8..."`

---

## ProviderSpecificParams

### Properties

#### connection?

```ts
connection?: string;
```

(workos) Specifies the connection to use for authentication

#### organization?

```ts
organization?: string;
```

(workos) Specifies the organization to use for authentication

---

## PublicKeyCredentialCreationOptions

### Properties

#### attestation?

```ts
attestation?: ConveyancePreference;
```

The attestation conveyance preference

#### attestationFormats?

```ts
attestationFormats?: AttestationFormat[];
```

The preferred attestation statement formats

#### authenticatorSelection?

```ts
authenticatorSelection?: AuthenticatorSelection;
```

#### challenge

```ts
challenge: string;
```

(`string`) - Base64url-encoded binary data

- Format - byte

#### excludeCredentials?

```ts
excludeCredentials?: PublicKeyCredentialDescriptor[];
```

A list of PublicKeyCredentialDescriptor objects representing public key credentials that are not acceptable to the caller

#### extensions?

```ts
extensions?: Record<string, unknown>;
```

Additional parameters requesting additional processing by the client and authenticator

#### hints?

```ts
hints?: PublicKeyCredentialHints[];
```

Hints to help guide the user through the experience

#### pubKeyCredParams

```ts
pubKeyCredParams: CredentialParameter[];
```

(`CredentialParameter[]`) - The desired credential types and their respective cryptographic parameters

#### rp

```ts
rp: RelyingPartyEntity;
```

(`RelyingPartyEntity`) -

#### timeout?

```ts
timeout?: number;
```

A time, in milliseconds, that the caller is willing to wait for the call to complete

#### user

```ts
user: UserEntity;
```

(`UserEntity`) -

---

## PublicKeyCredentialDescriptor

### Properties

#### id

```ts
id: string;
```

(`string`) - Base64url-encoded binary data

- Format - byte

#### transports?

```ts
transports?: AuthenticatorTransport[];
```

The authenticator transports that can be used

#### type

```ts
type: "public-key";
```

(`CredentialType`) - The valid credential types

---

## PublicKeyCredentialRequestOptions

### Properties

#### allowCredentials?

```ts
allowCredentials?: PublicKeyCredentialDescriptor[];
```

A list of CredentialDescriptor objects representing public key credentials acceptable to the caller

#### challenge

```ts
challenge: string;
```

(`string`) - Base64url-encoded binary data

- Format - byte

#### extensions?

```ts
extensions?: Record<string, unknown>;
```

Additional parameters requesting additional processing by the client and authenticator

#### hints?

```ts
hints?: PublicKeyCredentialHints[];
```

Hints to help guide the user through the experience

#### rpId?

```ts
rpId?: string;
```

The RP ID the credential should be scoped to

#### timeout?

```ts
timeout?: number;
```

A time, in milliseconds, that the caller is willing to wait for the call to complete

#### userVerification?

```ts
userVerification?: UserVerificationRequirement;
```

A requirement for user verification for the operation

---

## RefreshProviderTokenRequest

Request to refresh OAuth2 provider tokens

### Properties

#### refreshToken

```ts
refreshToken: string;
```

(`string`) - OAuth2 provider refresh token obtained from previous authentication

- Example - `"1//0gK8..."`

---

## RefreshTokenRequest

Request to refresh an access token

### Properties

#### refreshToken

```ts
refreshToken: string;
```

(`string`) - Refresh token used to generate a new access token

- Example - `"2c35b6f3-c4b9-48e3-978a-d4d0f1d42e24"`
- Pattern - \b[0-9a-f]{8}\b-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-\b[0-9a-f]{12}\b

---

## RelyingPartyEntity

### Properties

#### id

```ts
id: string;
```

(`string`) - A unique identifier for the Relying Party entity, which sets the RP ID

#### name

```ts
name: string;
```

(`string`) - A human-palatable name for the entity

---

## Session

User authentication session containing tokens and user information

### Extended by

- [`StoredSession`](./index#storedsession)

### Properties

#### accessToken

```ts
accessToken: string;
```

(`string`) - JWT token for authenticating API requests

- Example - `"eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9..."`

#### accessTokenExpiresIn

```ts
accessTokenExpiresIn: number;
```

(`number`) - Expiration time of the access token in seconds

- Example - `900`
- Format - int64

#### refreshToken

```ts
refreshToken: string;
```

(`string`) - Token used to refresh the access token

- Example - `"2c35b6f3-c4b9-48e3-978a-d4d0f1d42e24"`
- Pattern - \b[0-9a-f]{8}\b-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-\b[0-9a-f]{12}\b

#### refreshTokenId

```ts
refreshTokenId: string;
```

(`string`) - Identifier for the refresh token

- Example - `"2c35b6f3-c4b9-48e3-978a-d4d0f1d42e24"`
- Pattern - \b[0-9a-f]{8}\b-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-\b[0-9a-f]{12}\b

#### user?

```ts
user?: User;
```

User profile and account information

---

## SessionPayload

Container for session information

### Properties

#### session?

```ts
session?: Session;
```

User authentication session containing tokens and user information

---

## SignInAnonymousRequest

### Properties

#### displayName?

```ts
displayName?: string;
```

Example - `"John Smith"`

#### locale?

```ts
locale?: string;
```

A two or three characters locale
Example - `"en"`
MinLength - 2
MaxLength - 3

#### metadata?

```ts
metadata?: Record<string, unknown>;
```

Example - `{"firstName":"John","lastName":"Smith"}`

---

## SignInEmailPasswordRequest

Request to authenticate using email and password

### Properties

#### email

```ts
email: string;
```

(`string`) - User's email address

- Example - `"john.smith@nhost.io"`
- Format - email

#### password

```ts
password: string;
```

(`string`) - User's password

- Example - `"Str0ngPassw#ord-94|%"`
- MinLength - 3
- MaxLength - 50

---

## SignInEmailPasswordResponse

Response for email-password authentication that may include a session or MFA challenge

### Properties

#### mfa?

```ts
mfa?: MFAChallengePayload;
```

Challenge payload for multi-factor authentication

#### session?

```ts
session?: Session;
```

User authentication session containing tokens and user information

---

## SignInIdTokenRequest

### Properties

#### idToken

```ts
idToken: string;
```

(`string`) - Apple ID token

#### nonce?

```ts
nonce?: string;
```

Nonce used during sign in process

#### options?

```ts
options?: SignUpOptions;
```

#### provider

```ts
provider: IdTokenProvider;
```

(`IdTokenProvider`) -

---

## SignInMfaTotpRequest

### Properties

#### otp

```ts
otp: string;
```

(`string`) - One time password

#### ticket

```ts
ticket: string;
```

(`string`) - Ticket

- Pattern - ^mfaTotp:.*$

---

## SignInOidcIdTokenRequest

### Properties

#### idToken

```ts
idToken: string;
```

(`string`) - Signed ID token issued by the configured OIDC provider

- MinLength - 1
- MaxLength - 16384

#### nonce?

```ts
nonce?: string;
```

Original random nonce whose SHA-256 hex digest was sent to the identity provider. Required unless the provider disables nonce checks.
MinLength - 1
MaxLength - 256

#### options?

```ts
options?: SignUpOptions;
```

---

## SignInOidcParams

Parameters for the signInOidc method.

### Properties

#### allowedRoles?

```ts
allowedRoles?: string[];
```

Allowed roles for a new user

#### codeChallenge

```ts
codeChallenge: string;
```

(OIDCBrowserCodeChallenge) - Base64url-encoded S256 challenge for the Auth authorization code.

- Base64url-encoded S256 challenge derived from the application's PKCE verifier

#### defaultRole?

```ts
defaultRole?: string;
```

Default role for a new user

#### displayName?

```ts
displayName?: string;
```

Display name for a new user

#### locale?

```ts
locale?: string;
```

Locale for a new user

#### metadata?

```ts
metadata?: Record<string, unknown>;
```

JSON-encoded metadata for a new user

#### redirectTo?

```ts
redirectTo?: string;
```

Allowed application URL to return to after the OIDC flow

#### state?

```ts
state?: string;
```

Application state to include in the callback redirect

---

## SignInOTPEmailRequest

### Properties

#### email

```ts
email: string;
```

(`string`) - A valid email

- Example - `"john.smith@nhost.io"`
- Format - email

#### options?

```ts
options?: SignUpOptions;
```

---

## SignInOTPEmailVerifyRequest

### Properties

#### email

```ts
email: string;
```

(`string`) - A valid email

- Example - `"john.smith@nhost.io"`
- Format - email

#### otp

```ts
otp: string;
```

(`string`) - One time password

---

## SignInOTPEmailVerifyResponse

### Properties

#### session?

```ts
session?: Session;
```

User authentication session containing tokens and user information

---

## SignInPasswordlessEmailRequest

### Properties

#### codeChallenge?

```ts
codeChallenge?: string;
```

PKCE code challenge (S256). When provided, the verification redirect will contain an authorization code instead of a refresh token.
Pattern - ^[A-Za-z0-9_-]{43}$
MinLength - 43
MaxLength - 43

#### email

```ts
email: string;
```

(`string`) - A valid email

- Example - `"john.smith@nhost.io"`
- Format - email

#### options?

```ts
options?: SignUpOptions;
```

---

## SignInPasswordlessSmsOtpRequest

### Properties

#### otp

```ts
otp: string;
```

(`string`) - One-time password received by SMS

#### phoneNumber

```ts
phoneNumber: string;
```

(`string`) - Phone number of the user

- Example - `"+123456789"`

---

## SignInPasswordlessSmsOtpResponse

### Properties

#### mfa?

```ts
mfa?: MFAChallengePayload;
```

Challenge payload for multi-factor authentication

#### session?

```ts
session?: Session;
```

User authentication session containing tokens and user information

---

## SignInPasswordlessSmsRequest

### Properties

#### options?

```ts
options?: SignUpOptions;
```

#### phoneNumber

```ts
phoneNumber: string;
```

(`string`) - Phone number of the user

- Example - `"+123456789"`

---

## SignInPATRequest

### Properties

#### personalAccessToken

```ts
personalAccessToken: string;
```

(`string`) - PAT

- Example - `"2c35b6f3-c4b9-48e3-978a-d4d0f1d42e24"`
- Pattern - \b[0-9a-f]{8}\b-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-\b[0-9a-f]{12}\b

---

## SignInProviderParams

Parameters for the signInProvider method.

### Properties

#### allowedRoles?

```ts
allowedRoles?: string[];
```

Array of allowed roles for the user

#### codeChallenge?

```ts
codeChallenge?: string;
```

PKCE code challenge (S256). When provided, the callback redirect will contain an authorization code instead of a refresh token.

#### connect?

```ts
connect?: string;
```

If set, this means that the user is already authenticated and wants to link their account. This needs to be a valid JWT access token.

#### defaultRole?

```ts
defaultRole?: string;
```

Default role for the user

#### displayName?

```ts
displayName?: string;
```

Display name for the user

#### locale?

```ts
locale?: string;
```

A two or three characters locale

#### metadata?

```ts
metadata?: Record<string, unknown>;
```

Additional metadata for the user (JSON encoded string)

#### providerSpecificParams?

```ts
providerSpecificParams?: ProviderSpecificParams;
```

Additional provider-specific parameters

#### redirectTo?

```ts
redirectTo?: string;
```

URI to redirect to

#### state?

```ts
state?: string;
```

Opaque state value to be returned by the provider

#### upstreamParams?

```ts
upstreamParams?: Record<string, string>;
```

Extra parameters forwarded to the upstream OAuth2 provider's authorization URL. Reserved OAuth2/OIDC parameters are rejected.

- Extra parameters forwarded to the upstream OAuth2 provider's authorization URL (e.g. Google's prompt or login_hint). Reserved OAuth2/OIDC parameters are rejected.

---

## SignInWebauthnRequest

### Properties

#### email?

```ts
email?: string;
```

A valid email
Example - `"john.smith@nhost.io"`
Format - email

---

## SignInWebauthnVerifyRequest

### Properties

#### credential

```ts
credential: CredentialAssertionResponse;
```

(`CredentialAssertionResponse`) -

#### email?

```ts
email?: string;
```

A valid email. Deprecated, no longer used
Example - `"john.smith@nhost.io"`
Format - email

---

## SignOutRequest

### Properties

#### all?

```ts
all?: boolean;
```

Sign out from all connected devices. Refresh tokens issued to OAuth2 clients and personal access tokens stay valid.

#### refreshToken?

```ts
refreshToken?: string;
```

Refresh token for the current session

---

## SignUpEmailPasswordRequest

Request to register a new user with email and password

### Properties

#### codeChallenge?

```ts
codeChallenge?: string;
```

PKCE code challenge (S256). When provided and email verification is required, the verification redirect will contain an authorization code instead of a refresh token.
Pattern - ^[A-Za-z0-9_-]{43}$
MinLength - 43
MaxLength - 43

#### email

```ts
email: string;
```

(`string`) - Email address for the new user account

- Example - `"john.smith@nhost.io"`
- Format - email

#### options?

```ts
options?: SignUpOptions;
```

#### password

```ts
password: string;
```

(`string`) - Password for the new user account

- Example - `"Str0ngPassw#ord-94|%"`
- MinLength - 3
- MaxLength - 50

---

## SignUpIdTokenRequest

### Properties

#### idToken

```ts
idToken: string;
```

(`string`) - Apple or Google ID token

#### nonce?

```ts
nonce?: string;
```

Nonce used during sign in process

#### options?

```ts
options?: SignUpOptions;
```

#### provider

```ts
provider: IdTokenProvider;
```

(`IdTokenProvider`) -

---

## SignUpOidcIdTokenRequest

### Properties

#### idToken

```ts
idToken: string;
```

(`string`) - Signed ID token issued by the configured OIDC provider

- MinLength - 1
- MaxLength - 16384

#### nonce?

```ts
nonce?: string;
```

Original random nonce whose SHA-256 hex digest was sent to the identity provider. Required unless the provider disables nonce checks.
MinLength - 1
MaxLength - 256

#### options?

```ts
options?: SignUpOptions;
```

---

## SignUpOidcParams

Parameters for the signUpOidc method.

### Properties

#### allowedRoles?

```ts
allowedRoles?: string[];
```

Allowed roles for a new user

#### codeChallenge

```ts
codeChallenge: string;
```

(OIDCBrowserCodeChallenge) - Base64url-encoded S256 challenge for the Auth authorization code.

- Base64url-encoded S256 challenge derived from the application's PKCE verifier

#### defaultRole?

```ts
defaultRole?: string;
```

Default role for a new user

#### displayName?

```ts
displayName?: string;
```

Display name for a new user

#### locale?

```ts
locale?: string;
```

Locale for a new user

#### metadata?

```ts
metadata?: Record<string, unknown>;
```

JSON-encoded metadata for a new user

#### redirectTo?

```ts
redirectTo?: string;
```

Allowed application URL to return to after the OIDC flow

#### state?

```ts
state?: string;
```

Application state to include in the callback redirect

---

## SignUpOptions

### Properties

#### allowedRoles?

```ts
allowedRoles?: string[];
```

Example - `["me","user"]`

#### defaultRole?

```ts
defaultRole?: string;
```

Example - `"user"`

#### displayName?

```ts
displayName?: string;
```

Example - `"John Smith"`
Pattern - ^[\p{L}\p{N}\p{S} ,.'-]+$
MaxLength - 32

#### locale?

```ts
locale?: string;
```

A two or three characters locale
Example - `"en"`
MinLength - 2
MaxLength - 3

#### metadata?

```ts
metadata?: Record<string, unknown>;
```

Example - `{"firstName":"John","lastName":"Smith"}`

#### redirectTo?

```ts
redirectTo?: string;
```

Example - `"https://my-app.com/catch-redirection"`
Format - uri

---

## SignUpOTPEmailRequest

### Properties

#### email

```ts
email: string;
```

(`string`) - A valid email

- Example - `"john.smith@nhost.io"`
- Format - email

#### options?

```ts
options?: SignUpOptions;
```

---

## SignUpPasswordlessEmailRequest

### Properties

#### codeChallenge?

```ts
codeChallenge?: string;
```

PKCE code challenge (S256). When provided, the verification redirect will contain an authorization code instead of a refresh token.
Pattern - ^[A-Za-z0-9_-]{43}$
MinLength - 43
MaxLength - 43

#### email

```ts
email: string;
```

(`string`) - A valid email

- Example - `"john.smith@nhost.io"`
- Format - email

#### options?

```ts
options?: SignUpOptions;
```

---

## SignUpPasswordlessSmsRequest

### Properties

#### options?

```ts
options?: SignUpOptions;
```

#### phoneNumber

```ts
phoneNumber: string;
```

(`string`) - Phone number of the user

- Example - `"+123456789"`

---

## SignUpProviderParams

Parameters for the signUpProvider method.

### Properties

#### allowedRoles?

```ts
allowedRoles?: string[];
```

Array of allowed roles for the user

#### codeChallenge?

```ts
codeChallenge?: string;
```

PKCE code challenge (S256). When provided, the callback redirect will contain an authorization code instead of a refresh token.

#### defaultRole?

```ts
defaultRole?: string;
```

Default role for the user

#### displayName?

```ts
displayName?: string;
```

Display name for the user

#### locale?

```ts
locale?: string;
```

A two or three characters locale

#### metadata?

```ts
metadata?: Record<string, unknown>;
```

Additional metadata for the user (JSON encoded string)

#### providerSpecificParams?

```ts
providerSpecificParams?: ProviderSpecificParams;
```

Additional provider-specific parameters

#### redirectTo?

```ts
redirectTo?: string;
```

URI to redirect to

#### state?

```ts
state?: string;
```

Opaque state value to be returned by the provider

#### upstreamParams?

```ts
upstreamParams?: Record<string, string>;
```

Extra parameters forwarded to the upstream OAuth2 provider's authorization URL. Reserved OAuth2/OIDC parameters are rejected.

- Extra parameters forwarded to the upstream OAuth2 provider's authorization URL (e.g. Google's prompt or login_hint). Reserved OAuth2/OIDC parameters are rejected.

---

## SignUpWebauthnRequest

### Properties

#### email

```ts
email: string;
```

(`string`) - A valid email

- Example - `"john.smith@nhost.io"`
- Format - email

#### options?

```ts
options?: SignUpOptions;
```

---

## SignUpWebauthnVerifyRequest

### Properties

#### codeChallenge?

```ts
codeChallenge?: string;
```

PKCE code challenge (S256). When provided and email verification is required, the verification redirect will contain an authorization code instead of a refresh token.
Pattern - ^[A-Za-z0-9_-]{43}$
MinLength - 43
MaxLength - 43

#### credential

```ts
credential: CredentialCreationResponse;
```

(`CredentialCreationResponse`) -

#### nickname?

```ts
nickname?: string;
```

Nickname for the security key

#### options?

```ts
options?: SignUpOptions;
```

---

## TokenExchangeRequest

Request to exchange an authorization code for a session using PKCE

### Properties

#### code

```ts
code: string;
```

(`string`) - The authorization code received from the redirect

#### codeVerifier

```ts
codeVerifier: string;
```

(`string`) - The original PKCE code verifier (43-128 characters)

- MinLength - 43
- MaxLength - 128

---

## TotpGenerateResponse

Response containing TOTP setup information for MFA

### Properties

#### imageUrl

```ts
imageUrl: string;
```

(`string`) - URL to QR code image for scanning with an authenticator app

- Example - `"data:image/png;base64,iVBORw0KGg..."`

#### totpSecret

```ts
totpSecret: string;
```

(`string`) - TOTP secret key for manual setup with an authenticator app

- Example - `"ABCDEFGHIJK23456"`

---

## User

User profile and account information

### Properties

#### activeMfaType?

```ts
activeMfaType?: string;
```

Active MFA type for the user

#### avatarUrl

```ts
avatarUrl: string;
```

(`string`) - URL to the user's profile picture

- Example - `"https://myapp.com/avatars/user123.jpg"`

#### createdAt

```ts
createdAt: string;
```

(`string`) - Timestamp when the user account was created

- Example - `"2023-01-15T12:34:56Z"`
- Format - date-time

#### defaultRole

```ts
defaultRole: string;
```

(`string`) - Default authorization role for the user

- Example - `"user"`

#### displayName

```ts
displayName: string;
```

(`string`) - User's display name

- Example - `"John Smith"`

#### email?

```ts
email?: string;
```

User's email address
Example - `"john.smith@nhost.io"`
Format - email

#### emailVerified

```ts
emailVerified: boolean;
```

(`boolean`) - Whether the user's email has been verified

- Example - `true`

#### id

```ts
id: string;
```

(`string`) - Unique identifier for the user

- Example - `"2c35b6f3-c4b9-48e3-978a-d4d0f1d42e24"`
- Pattern - \b[0-9a-f]{8}\b-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-\b[0-9a-f]{12}\b

#### isAnonymous

```ts
isAnonymous: boolean;
```

(`boolean`) - Whether this is an anonymous user account

- Example - `false`

#### locale

```ts
locale: string;
```

(`string`) - User's preferred locale (language code)

- Example - `"en"`
- MinLength - 2
- MaxLength - 3

#### metadata

```ts
metadata: (Record<string, unknown>) | null;
```

(`Record<string, unknown> | null`) - Custom metadata associated with the user

- Example - `{"firstName":"John","lastName":"Smith"}`

#### phoneNumber?

```ts
phoneNumber?: string;
```

User's phone number
Example - `"+12025550123"`

#### phoneNumberVerified

```ts
phoneNumberVerified: boolean;
```

(`boolean`) - Whether the user's phone number has been verified

- Example - `false`

#### roles

```ts
roles: string[];
```

(`string[]`) - List of roles assigned to the user

- Example - `["user","customer"]`

---

## UserDeanonymizeRequest

### Properties

#### codeChallenge?

```ts
codeChallenge?: string;
```

PKCE code challenge (S256). When provided, the verification redirect will contain an authorization code instead of a refresh token.
Pattern - ^[A-Za-z0-9_-]{43}$
MinLength - 43
MaxLength - 43

#### connection?

```ts
connection?: string;
```

Deprecated, will be ignored

#### email

```ts
email: string;
```

(`string`) - A valid email

- Example - `"john.smith@nhost.io"`
- Format - email

#### options?

```ts
options?: SignUpOptions;
```

#### password?

```ts
password?: string;
```

A password of minimum 3 characters
Example - `"Str0ngPassw#ord-94|%"`
MinLength - 3
MaxLength - 50

#### signInMethod

```ts
signInMethod: UserDeanonymizeRequestSignInMethod;
```

(`UserDeanonymizeRequestSignInMethod`) - Which sign-in method to use

---

## UserDeanonymizeSmsRequest

### Properties

#### options?

```ts
options?: SignUpOptions;
```

#### phoneNumber

```ts
phoneNumber: string;
```

(`string`) - Phone number of the user

- Example - `"+123456789"`

---

## UserEmailChangeRequest

### Properties

#### codeChallenge?

```ts
codeChallenge?: string;
```

PKCE code challenge (S256). When provided, the verification redirect will contain an authorization code instead of a refresh token.
Pattern - ^[A-Za-z0-9_-]{43}$
MinLength - 43
MaxLength - 43

#### newEmail

```ts
newEmail: string;
```

(`string`) - A valid email

- Example - `"john.smith@nhost.io"`
- Format - email

#### options?

```ts
options?: OptionsRedirectTo;
```

---

## UserEmailSendVerificationEmailRequest

### Properties

#### codeChallenge?

```ts
codeChallenge?: string;
```

PKCE code challenge (S256). When provided, the verification redirect will contain an authorization code instead of a refresh token.
Pattern - ^[A-Za-z0-9_-]{43}$
MinLength - 43
MaxLength - 43

#### email

```ts
email: string;
```

(`string`) - A valid email

- Example - `"john.smith@nhost.io"`
- Format - email

#### options?

```ts
options?: OptionsRedirectTo;
```

---

## UserEntity

### Properties

#### displayName

```ts
displayName: string;
```

(`string`) - A human-palatable name for the user account, intended only for display

#### id

```ts
id: string;
```

(`string`) - The user handle of the user account entity

#### name

```ts
name: string;
```

(`string`) - A human-palatable name for the entity

---

## UserMfaRequest

Request to activate or deactivate multi-factor authentication

### Properties

#### activeMfaType?

```ts
activeMfaType?: UserMfaRequestActiveMfaType;
```

Type of MFA to activate. Use empty string to disable MFA.
Example - `"totp"`

#### code

```ts
code: string;
```

(`string`) - Verification code from the authenticator app when activating MFA

- Example - `"123456"`

---

## UserPasswordRequest

### Properties

#### newPassword

```ts
newPassword: string;
```

(`string`) - A password of minimum 3 characters

- Example - `"Str0ngPassw#ord-94|%"`
- MinLength - 3
- MaxLength - 50

#### ticket?

```ts
ticket?: string;
```

Ticket to reset the password, required if the user is not authenticated
Pattern - ^passwordReset\:.*$

---

## UserPasswordResetRequest

### Properties

#### codeChallenge?

```ts
codeChallenge?: string;
```

PKCE code challenge (S256). When provided, the verification redirect will contain an authorization code instead of a refresh token.
Pattern - ^[A-Za-z0-9_-]{43}$
MinLength - 43
MaxLength - 43

#### email

```ts
email: string;
```

(`string`) - A valid email

- Example - `"john.smith@nhost.io"`
- Format - email

#### options?

```ts
options?: OptionsRedirectTo;
```

---

## UserPhoneNumberChangeRequest

### Properties

#### newPhoneNumber

```ts
newPhoneNumber: string;
```

(`string`) - New phone number to bind to the user once verified via SMS OTP

- Example - `"+123456789"`

---

## UserPhoneNumberChangeVerifyRequest

### Properties

#### newPhoneNumber

```ts
newPhoneNumber: string;
```

(`string`) - The phone number that was previously requested via /user/phone-number/change

- Example - `"+123456789"`

#### otp

```ts
otp: string;
```

(`string`) - One-time password received via SMS at the new phone number

- Example - `"123456"`

---

## VerifyAddSecurityKeyRequest

### Properties

#### credential

```ts
credential: CredentialCreationResponse;
```

(`CredentialCreationResponse`) -

#### nickname?

```ts
nickname?: string;
```

Optional nickname for the security key

---

## VerifyAddSecurityKeyResponse

### Properties

#### id

```ts
id: string;
```

(`string`) - The ID of the newly added security key

- Example - `"123e4567-e89b-12d3-a456-426614174000"`

#### nickname?

```ts
nickname?: string;
```

The nickname of the security key if provided

---

## VerifyTicketParams

Parameters for the verifyTicket method.

### Properties

#### codeChallenge?

```ts
codeChallenge?: string;
```

PKCE code challenge (S256). When present, the redirect will contain an authorization code instead of a refresh token.

#### redirectTo

```ts
redirectTo: string;
```

(RedirectToQuery) - Target URL for the redirect

- Target URL for the redirect

#### ticket

```ts
ticket: string;
```

(TicketQuery) - Ticket

- Ticket

#### type?

```ts
type?: TicketTypeQuery;
```

Type of the ticket. Deprecated, no longer used

- Type of the ticket

---

## VerifyTokenRequest

### Properties

#### token?

```ts
token?: string;
```

Session access token to verify

# Type Aliases

## AttestationFormat

```ts
type AttestationFormat =
  | "packed"
  | "tpm"
  | "android-key"
  | "android-safetynet"
  | "fido-u2f"
  | "apple"
  | "none";
```

The attestation statement format

---

## AuthenticatorAttachment

```ts
type AuthenticatorAttachment = "platform" | "cross-platform";
```

The authenticator attachment modality

---

## AuthenticatorTransport

```ts
type AuthenticatorTransport =
  "usb" | "nfc" | "ble" | "smart-card" | "hybrid" | "internal";
```

The authenticator transports that can be used

---

## ConveyancePreference

```ts
type ConveyancePreference = "none" | "indirect" | "direct" | "enterprise";
```

The attestation conveyance preference

---

## CredentialType

```ts
type CredentialType = "public-key";
```

The valid credential types

---

## ElevationMethod

```ts
type ElevationMethod = "webauthn" | "totp" | "otp-email" | "otp-sms";
```

Method that can be used to elevate a session

---

## ErrorResponseError

```ts
type ErrorResponseError =
  | "default-role-must-be-in-allowed-roles"
  | "disabled-endpoint"
  | "disabled-user"
  | "user-already-exists"
  | "email-already-verified"
  | "forbidden-anonymous"
  | "internal-server-error"
  | "invalid-email-password"
  | "oidc-email-required"
  | "rate-limit-exceeded"
  | "invalid-request"
  | "locale-not-allowed"
  | "password-too-short"
  | "password-in-hibp-database"
  | "redirectTo-not-allowed"
  | "role-not-allowed"
  | "signup-disabled"
  | "unverified-user"
  | "user-not-anonymous"
  | "invalid-pat"
  | "invalid-refresh-token"
  | "invalid-ticket"
  | "disabled-mfa-totp"
  | "no-totp-secret"
  | "invalid-totp"
  | "mfa-type-not-found"
  | "totp-already-active"
  | "invalid-state"
  | "oauth-token-echange-failed"
  | "oauth-profile-fetch-failed"
  | "oauth-provider-error"
  | "invalid-otp"
  | "otp-too-many-attempts"
  | "cannot-send-sms"
  | "provider-account-already-linked";
```

Error code identifying the specific application error

---

## GetCode\_challenge\_method

```ts
type GetCode_challenge_method = "S256";
```

---

## IdTokenProvider

```ts
type IdTokenProvider = "apple" | "google";
```

---

## OAuth2IntrospectRequestToken\_type\_hint

```ts
type OAuth2IntrospectRequestToken_type_hint = "access_token" | "refresh_token";
```

---

## OAuth2RevokeRequestToken\_type\_hint

```ts
type OAuth2RevokeRequestToken_type_hint = "access_token" | "refresh_token";
```

---

## OAuth2TokenRequestGrant\_type

```ts
type OAuth2TokenRequestGrant_type = "authorization_code" | "refresh_token";
```

---

## OIDCBrowserCodeChallenge

```ts
type OIDCBrowserCodeChallenge = string;
```

Base64url-encoded S256 challenge derived from the application's PKCE verifier

---

## OIDCCodeChallenge

```ts
type OIDCCodeChallenge = string;
```

Base64url-encoded S256 challenge derived from the application's PKCE verifier

---

## OIDCDefaultRole

```ts
type OIDCDefaultRole = string;
```

---

## OIDCDisplayName

```ts
type OIDCDisplayName = string;
```

---

## OIDCLocale

```ts
type OIDCLocale = string;
```

---

## OidcProvider

```ts
type OidcProvider = string;
```

---

## OIDCRedirectTo

```ts
type OIDCRedirectTo = string;
```

---

## OIDCState

```ts
type OIDCState = string;
```

---

## OKResponse

```ts
type OKResponse = "OK";
```

---

## PublicKeyCredentialHints

```ts
type PublicKeyCredentialHints = "security-key" | "client-device" | "hybrid";
```

Hints to help guide the user through the experience

---

## RedirectToQuery

```ts
type RedirectToQuery = string;
```

Target URL for the redirect

---

## ResidentKeyRequirement

```ts
type ResidentKeyRequirement = "discouraged" | "preferred" | "required";
```

The resident key requirement

---

## SignInProvider

```ts
type SignInProvider =
  | "apple"
  | "github"
  | "google"
  | "linkedin"
  | "discord"
  | "spotify"
  | "twitch"
  | "gitlab"
  | "bitbucket"
  | "workos"
  | "azuread"
  | "entraid"
  | "strava"
  | "facebook"
  | "windowslive"
  | "twitter";
```

---

## TicketQuery

```ts
type TicketQuery = string;
```

Ticket

---

## TicketTypeQuery

```ts
type TicketTypeQuery =
  "emailVerify" | "emailConfirmChange" | "signinPasswordless" | "passwordReset";
```

Type of the ticket

---

## URLEncodedBase64

```ts
type URLEncodedBase64 = string;
```

Base64url-encoded binary data

---

## UserDeanonymizeRequestSignInMethod

```ts
type UserDeanonymizeRequestSignInMethod = "email-password" | "passwordless";
```

Which sign-in method to use

---

## UserMfaRequestActiveMfaType

```ts
type UserMfaRequestActiveMfaType = "totp" | "";
```

Type of MFA to activate. Use empty string to disable MFA.

---

## UserVerificationRequirement

```ts
type UserVerificationRequirement = "required" | "preferred" | "discouraged";
```

A requirement for user verification for the operation

# Functions

## createAPIClient()

```ts
function createAPIClient(
  baseURL: string,
  chainFunctions?: ChainFunction[],
): Client;
```

### Parameters

| Parameter         | Type                                        | Default value |
| ----------------- | ------------------------------------------- | ------------- |
| `baseURL`         | `string`                                    | `undefined`   |
| `chainFunctions?` | [`ChainFunction`](./fetch#chainfunction)[] | `[]`          |

### Returns

[`Client`](#client)

---

## generateCodeChallenge()

```ts
function generateCodeChallenge(verifier: string): Promise<string>;
```

Derive a S256 code challenge from a code verifier.

### Parameters

| Parameter  | Type     |
| ---------- | -------- |
| `verifier` | `string` |

### Returns

`Promise`&lt;`string`&gt;

---

## generateCodeVerifier()

```ts
function generateCodeVerifier(): string;
```

Generate a cryptographically random PKCE code verifier (43 base64url characters).

### Returns

`string`

---

## generatePKCEPair()

```ts
function generatePKCEPair(): Promise<{
  challenge: string;
  verifier: string;
}>;
```

Generate a PKCE code verifier and its S256 challenge in one call.

### Returns

`Promise`&lt;\{
`challenge`: `string`;
`verifier`: `string`;
\}&gt;

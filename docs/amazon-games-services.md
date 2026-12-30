# Amazon Games services

How the Amazon services behind the Amazon Games app work, as far as this client needs them.
The client is written from this page.

A statement the prototype has seen Amazon do carries `[validated YYYY-MM-DD]`. A mark at the
end of a paragraph, a list or a table covers all of it. A statement without a mark is our
understanding and no more. [What the prototype cannot show](#what-the-prototype-cannot-show)
lists what stays unvalidated, and [Not yet known](#not-yet-known) what nobody has an answer
to.

The prototype ran on 2026-12-30 against an account that owns nothing, signed in on
`amazon.com`. It made about thirty requests, at least two seconds apart.

## Client identity

Every call presents itself as the Amazon Games app for Windows.

- **Device type:** `A2UMVHOX7UP4V7`
- **App name:** `AGSLauncher for Windows`
- **App version:** `1.0.0`
- **Device model:** `Windows`
- **OS version:** `10.0.19044.0`
- **User-agent, the library:** `com.amazon.agslauncher.win/3.0.9202.1`
- **Key id, the library:** `d5dc8b8b-86c8-4fc4-ae93-18c0def5314d`

Amazon accepts these values as written. `[validated 2026-12-30]`

A sign-in belongs to a device: a serial number the client makes up, registered under the
device type above.

What Amazon checks of the identity:

- **The key id is checked.** A library call with another key id is refused: see
  [The library](#the-library).
- **The app version is not checked when renewing.** A made-up one renews all the same.
- **The library's user-agent is not checked.** A made-up one gets the library all the same.
- **The sign-in service asks for no user-agent of its own.** Registering, renewing and signing
  out were sent with the HTTP library's default user-agent and accepted.

`[validated 2026-12-30]`

Whether a made-up device type, app name, device model or OS version is refused when
registering was not tried.

## Signing in

Signing in has two steps with the player's browser in between. Nothing is sent to Amazon in
the first.

### Starting to sign in

The client makes up three values:

- **Device serial:** 32 hexadecimal characters, random.
- **Client id:** the text `<serial>#<device type>`, written as the hexadecimal of its bytes.
- **Code verifier:** 32 random bytes, base64url without padding. Its **challenge** is the
  SHA-256 of the verifier, base64url without padding.

The player opens this address, on one line, in a browser:

```
https://www.amazon.com/ap/signin
  ?openid.ns=http://specs.openid.net/auth/2.0
  &openid.claimed_id=http://specs.openid.net/auth/2.0/identifier_select
  &openid.identity=http://specs.openid.net/auth/2.0/identifier_select
  &openid.mode=checkid_setup
  &openid.oa2.scope=device_auth_access
  &openid.ns.oa2=http://www.amazon.com/ap/ext/oauth/2
  &openid.oa2.response_type=code
  &openid.oa2.code_challenge_method=S256
  &openid.oa2.client_id=device:<client id>
  &openid.return_to=https://www.amazon.com
  &openid.assoc_handle=amzn_sonic_games_launcher
  &pageId=amzn_sonic_games_launcher
  &openid.oa2.code_challenge=<challenge>
```

After signing in, the browser lands on `https://www.amazon.com/` with a query that has
`openid.oa2.authorization_code` among other `openid.` parameters. That value is the code.
`[validated 2026-12-30]`

The code works once: sent a second time it is refused. `[validated 2026-12-30]` It is taken
to be short-lived; how long it lives is not known.

The serial, client id and verifier are needed again to finish, so the caller keeps them until
then.

The browser was on the machine that registered the device. Nothing in the address or the
registration names a machine, but a browser elsewhere was not tried.

**Only `amazon.com`.** The same address on `www.amazon.de`, with `openid.return_to` changed to
match, is answered with a page saying the address does not exist. `[validated 2026-12-30]`
Other Amazon sites were not tried.

### Registering the device

```
POST https://api.amazon.com/auth/register
Content-Type: application/json

{
  "auth_data": {
    "authorization_code": "<code>",
    "client_domain": "DeviceLegacy",
    "client_id": "<client id>",
    "code_algorithm": "SHA-256",
    "code_verifier": "<verifier>",
    "use_global_authentication": false
  },
  "registration_data": {
    "app_name": "<app name>",
    "app_version": "<app version>",
    "device_model": "<device model>",
    "device_name": null,
    "device_serial": "<serial>",
    "device_type": "<device type>",
    "domain": "Device",
    "os_version": "<os version>"
  },
  "requested_extensions": ["customer_info", "device_info"],
  "requested_token_type": ["bearer", "mac_dms"],
  "user_context_map": {}
}
```

The answer is a 200 with a JSON document that has `request_id` and, under
`response.success`:

| Field | Meaning |
|---|---|
| `tokens.bearer.access_token` | Sent on every other call. Begins with `Atna\|` |
| `tokens.bearer.refresh_token` | Renews the access token. Begins with `Atnr\|` |
| `tokens.bearer.expires_in` | Seconds the access token lives, as text: `"3600"` |
| `tokens.mac_dms.device_private_key`, `tokens.mac_dms.adp_token` | A second kind of credential for the device. No call in this page uses it |
| `customer_id` | The Amazon account's id, of the shape `amzn1.account.<text>` |
| `extensions.customer_info.user_id` | The same id again |
| `extensions.customer_info.name`, `.given_name` | The account holder's name |
| `extensions.customer_info.home_region` | The account's region, two letters |
| `extensions.customer_info.account_pool` | `Amazon` |
| `extensions.age_classification` | `ADULT` |
| `extensions.device_info.device_name` | The device's name |
| `extensions.device_info.device_serial_number`, `.device_type` | As sent |

`[validated 2026-12-30]`

**The device's name.** With `device_name` sent as `null`, Amazon names the device
`<given name>'s Amazon Games`. With a text, the answer gives that text back as the name.
`[validated 2026-12-30]`

Registering a second device for the same account leaves the first as it was: both renew and
both get the library. `[validated 2026-12-30]`

The registration is taken to put a device on the player's Amazon account, where the player
can see and remove it. Where the account shows it was not found.

### Renewing

```
POST https://api.amazon.com/auth/token
Content-Type: application/json

{
  "source_token": "<refresh token>",
  "source_token_type": "refresh_token",
  "requested_token_type": "access_token",
  "app_name": "<app name>",
  "app_version": "<app version>"
}
```

The answer is a 200 with a JSON document:

| Field | Meaning |
|---|---|
| `access_token` | The new access token |
| `expires_in` | Seconds it lives, as a number: `3600`. Registering gives it as text |
| `token_type` | `bearer` |
| `response.token`, `response.token_expires_in`, `response.token_type` | The same again, with the seconds as text and the type as `bearer_token` |
| `age_classification.age_classification` | `ADULT` |
| `request_id` | Names the request |

The answer has no refresh token: the one from registering stays. It still renewed five hours
after registering. `[validated 2026-12-30]`

### Signing out

```
POST https://api.amazon.com/auth/deregister
Authorization: bearer <access token>
Content-Type: application/json

{"requested_extensions": ["customer_info", "device_info"]}
```

The answer is a 200 with `{"request_id": "…", "response": {"success": {}}}`. It ends the
device's tokens:

- Renewing with its refresh token is refused like a refresh token Amazon never issued.
- A library call with its access token is answered with a 500: see [The library](#the-library).
- Signing out again with the same access token is answered with the same 200.

`[validated 2026-12-30]`

The tokens do not end at once. A library call and a renewal sent right after the 200 were
both still answered as before signing out; two seconds later, and from then on, both were
refused. `[validated 2026-12-30]`

It is taken to remove the device from the player's Amazon account as well.

### What Amazon refuses

The sign-in service refuses with a 400 and a JSON document. The documents differ by call.

| What was sent | Answer |
|---|---|
| A code used before, or one Amazon never issued, when registering | 400. `response.error.code` is `InvalidValue`, `response.error.message` is `One or more provided values are invalid.` |
| A refresh token Amazon never issued, or one of a signed-out device, when renewing | 400. `error` is `InvalidValue` and `error_description` is `The request has an invalid parameter : source_token`. The same two are under `response.error` as `code` and `message` |
| An access token Amazon never issued, when signing out | 400. `response.error.code` is `InvalidToken`, `response.error.message` is `One or more tokens are invalid.` |

Each document also has `request_id`. The first two have a long opaque text as well
(`response.error.index`, `error_index`). `[validated 2026-12-30]`

## The library

```
POST https://gaming.amazon.com/api/distribution/entitlements
X-Amz-Target: com.amazon.animusdistributionservice.entitlement.AnimusEntitlementsService.GetEntitlements
x-amzn-token: <access token>
User-Agent: <user-agent, the library>
Content-Type: application/json
Content-Encoding: amz-1.0

{
  "Operation": "GetEntitlements",
  "clientId": "Sonic",
  "syncPoint": null,
  "nextToken": null,
  "maxResults": 50,
  "productIdFilter": null,
  "keyId": "<key id>",
  "hardwareHash": "<hash>"
}
```

`hardwareHash` is the SHA-256 of the device serial, in upper-case hexadecimal.

An account that owns nothing is answered with a 200 whose whole document is
`{"entitlements": []}`. `[validated 2026-12-30]`

For that account `hardwareHash` is not checked: 64 zeros and a text that is no hash get the
same answer. `[validated 2026-12-30]` Whether it matters for an account that owns something
is not known.

The answer has `entitlements`, a list, and `nextToken` when there is a further page. A further
page is the same request with that `nextToken`. The library is complete when an answer has no
`nextToken`.

An entitlement is one thing the account owns. Each has an `id` and a `product` with at least
`id` (of the shape `amzn1.adg.product.<uuid>`) and `title`.

What the library refuses is not always JSON, and a refusal that is not JSON has no
`Content-Type`:

| What was sent | Answer |
|---|---|
| An access token Amazon never issued | 401. The body is the text `<NotAuthorizedException/>` |
| The access token of a signed-out device | 500. The body is the text `<InternalFailure/>`, the same on every try |
| Another `keyId` | 400. The body is JSON: `{"__type": "com.amazon.animusdistributionservice#InvalidKeyException"}` |

`[validated 2026-12-30]`

An access token that has run out is taken to be answered with a 401 or a 403, not with a 200.
That is not validated, and the 500 for a signed-out device's token shows that Amazon does not
answer every access token it no longer accepts with a 401.

`syncPoint` is a date. Sent as a number it is accepted: 0, the current time in seconds, the
current time in milliseconds and an hour ago in seconds each get, for an account that owns
nothing, the same 200 with `{"entitlements": []}` as `null` does. Sent as text it is refused,
whatever the text (empty, made up, a time in digits, an RFC 3339 time): a 400 whose body is
JSON, `{"__type": "com.amazon.coral.service#SerializationException", "Message": "STRING_VALUE
cannot be converted to Date"}`. `[validated 2026-12-30]`

It is taken to ask for only what changed since that date. Not known, and not to be seen with
an account that owns nothing:

- whether the number counts seconds or milliseconds: Amazon accepts both and answers both the
  same,
- what the answer holds when something changed, and whether it tells what the account no
  longer owns,
- whether an answer names the date to ask with next. The answer to an account that owns
  nothing names none.

The client does not offer `syncPoint` until an account can show these: the library call
always sends `null` and gets the whole library. A date in the wrong unit would be answered
like "nothing changed", which a caller could not tell from the truth.

## Rate limits

No answer the prototype got speaks of a limit, in a header or in a body, and none of its
requests was slowed or refused for coming too fast. `[validated 2026-12-30]`

Nothing is known about how fast these services may be called or how they say "slow down". The
client waits on a 429 and honours `Retry-After`.

## What the prototype cannot show

The prototype's account owns nothing, and the prototype checked only what Amazon answers at
once. These stay unvalidated until an account that owns enough has been used, or until Amazon
is seen doing them, and the client acts on them as
[ADR 0001](adr/0001-acting-on-what-the-prototype-could-not-see.md) says:

- What an entitlement holds, beyond what the page above says.
- How a further page is asked for, and that an answer without `nextToken` is the last.
- What a failed page looks like.
- What an access token that has run out gets on a library call. The prototype sent a token
  Amazon never issued and the token of a signed-out device, which are not the same.
- How long a refresh token lives.
- What a `syncPoint` answer holds when something changed, and the unit of its date.
- Rate limits.

## Not yet known

**Signing in**

- Does the sign-in address work from a browser on another machine than the one that registers
  the device?
- Can a player sign in on any Amazon site but `amazon.com`? `amazon.de` does not have the
  address.
- How long does the authorization code live?
- What does Amazon answer when it wants something from the player first, such as a
  confirmation by e-mail or a second factor? Does that happen in the browser only?

**The device**

- What does the player's Amazon account show for the device, and where?
- Does signing out remove the device from what the account shows?
- Does a sign-in whose device the player removed at Amazon fail like one that was signed out?

**The identity**

- Is a made-up device type, app name, device model or OS version refused when registering?
- What are `clientId` and `keyId` in the library request, and are they the same for everyone?
  Another `keyId` is refused; another `clientId` was not tried.
- Is `hardwareHash` checked for an account that owns something?

**The library**

- What does each entitlement and its product hold, in full? What tells a game from DLC and
  from anything else an account can own?
- Is anything about the product in the player's language or country, and can the caller
  choose which?
- Is there anything else the app's services tell about the account or what it owns?

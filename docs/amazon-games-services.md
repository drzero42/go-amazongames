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

`cmd/librarycheck` ran on 2026-12-31 against an account that owns 261 things, and its report
is in issue #16. It made 34 requests to the library: six 150 milliseconds apart, the rest a
second apart. What it showed is
marked `[validated 2026-12-31]`. The report holds field names and what values look like, not
the values, so a statement about a value says only that.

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
same answer. `[validated 2026-12-30]` Nor is it for an account that owns something: with 64
zeros the first page came back as with the device's own hash. `[validated 2026-12-31]`

The answer has `entitlements`, a list, and `nextToken` when there is a further page. A further
page is the same request with that `nextToken`. The library is complete when an answer has no
`nextToken`. A library of 261 was six pages: five of 50, each with a `nextToken` of about
1,200 characters, and one of 11 without. `[validated 2026-12-31]`

An entitlement is one thing the account owns. Each of the 261 has an `id` and a `product`
with an `id` and a `title`, and no two share an `id` or a product. `[validated 2026-12-31]`

### What an entitlement holds

| Field | What it holds |
|---|---|
| `id` | A uuid |
| `__type` | One text of 48 characters, the same for all |
| `state` | `LIVE` for all |
| `signature` | `SignatureIsALie` for all |
| `entitlementDateFromEpoch` | A text of 13 digits: a date in milliseconds |
| `lastModifiedDate` | A number with a fraction |
| `channelId` | A uuid, on about half, with few different values |
| `product` | What the entitlement is for |

And `product`:

| Field | What it holds |
|---|---|
| `id` | `amzn1.adg.product.<uuid>` for 244, a bare uuid for 17 |
| `title` | A text, never empty |
| `description` | A text |
| `productLine` | One text of 10 characters, the same for all |
| `sku` | `amzn1.resource.…` for all but 4 |
| `domainId` | A uuid, different for each |
| `vendorId` | A uuid for all but one. 22 different vendors |
| `asinVersion` | `1` for all |
| `productDetail.iconUrl` | An address of an image |
| `productDetail.details` | See below |

And `product.productDetail.details`:

| Field | What it holds |
|---|---|
| `developer`, `publisher` | A text |
| `otherDevelopers` | A list of texts, empty for most |
| `releaseDate` | A date and time |
| `genres`, `keywords`, `gameModes` | Lists of texts. The game modes are `Single Player`, `Multiplayer`, `Co-operative` and `Split screen` |
| `esrbRating`, `pegiRating`, `uskRating` | A text such as `Teen`, `PEGI 12`, `USK ab 12` or `Unrated` |
| `shortDescription` | A text, on two in three |
| `logoUrl`, `backgroundUrl1`, `backgroundUrl2`, `pgCrownImageUrl` | An address of an image |
| `screenshots` | A list of addresses of images, empty for most |
| `websites` | An object. `OFFICIAL` is an address, on all. `STEAM`, `GOG`, `TWITCH`, `TWITTER`, `FACEBOOK`, `INSTAGRAM` and `REDDIT` are on all but 9, each an address or `null`: 198 have a Steam address and 113 a GOG one |
| `legacyProductIds` | A list of ids, on 36: bare uuids and `amzn1.adg.product.<uuid>` |

`[validated 2026-12-31]`

`legacyProductIds` is taken to hold ids the product had before. Nothing in these 261 tells a
game from DLC: `productLine` is the same for all, and no field names a type.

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

`syncPoint` is a date, and the answer holds the entitlements that changed since. Sent as a
number it is accepted: 0, the current time in seconds, the
current time in milliseconds and an hour ago in seconds each get, for an account that owns
nothing, the same 200 with `{"entitlements": []}` as `null` does. Sent as text it is refused,
whatever the text (empty, made up, a time in digits, an RFC 3339 time): a 400 whose body is
JSON, `{"__type": "com.amazon.coral.service#SerializationException", "Message": "STRING_VALUE
cannot be converted to Date"}`. `[validated 2026-12-30]`

For the account that owns 261:

- **The number counts seconds.** A year back got 17 entitlements, 30 days back got 1, and the
  start of the run got none.
- **A number too large is not refused.** Each of those dates in milliseconds got the whole
  library, as `null` does. So does 0.
- **The answer is pages of entitlements**, read like the library's, and each entitlement has
  the fields a library's has and no other. All of them were in the library.
- **No answer names the date to ask with next.**

`[validated 2026-12-31]`

Not known:

- whether the answer tells what the account no longer owns, and how. Every entitlement seen
  has the `state` `LIVE`, so another `state` may be how,
- which of an entitlement's dates the `syncPoint` is compared with.

The library call always sends `null` and gets the whole library. What changed since a date
is a call of its own, which sends the date in seconds and does not send one that is less than
a second after the start of 1970: 0 gets the whole library, which is not what changed. Since it is not known
whether an answer tells what the account no longer owns, what changed cannot stand in for the
library when a caller removes what is gone.

## Rate limits

No answer the prototype got speaks of a limit, in a header or in a body, and none of its
requests was slowed or refused for coming too fast. `[validated 2026-12-30]` Nor was any of
34 requests to the library, six of them 150 milliseconds apart and the rest a second apart,
and no header of their answers names a limit. `[validated 2026-12-31]`

Nothing is known about how fast these services may be called or how they say "slow down". The
client waits on a 429 and honours `Retry-After`.

## What the prototype cannot show

The prototype's account owns nothing, and the prototype checked only what Amazon answers at
once. What an entitlement holds and how a further page is asked for have since been seen with
an account that owns enough. These stay unvalidated until Amazon is seen doing them, and the
client acts on them as
[ADR 0001](adr/0001-acting-on-what-the-prototype-could-not-see.md) says:

- What a failed page looks like.
- What an access token that has run out gets on a library call. The prototype sent a token
  Amazon never issued and the token of a signed-out device, which are not the same.
- How long a refresh token lives.
- What a `syncPoint` answer holds when the account no longer owns something.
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

**The library**

- What are the values of `__type` and `productLine`? What tells a game from DLC and from
  anything else an account can own?
- Does a product's id change, as `legacyProductIds` suggests, and what does the entitlement
  look like after?
- Is anything about the product in the player's language or country, and can the caller
  choose which?
- Is there anything else the app's services tell about the account or what it owns?

# Amazon Games services

How the Amazon services behind the Amazon Games app work, as far as this client needs them.
The client is written from this page.

**Nothing here is validated yet.** Each statement is our understanding until the prototype has
seen Amazon do it. A statement Amazon confirms gets `[validated YYYY-MM-DD]` after it; one
Amazon contradicts is corrected first. [Not yet known](#not-yet-known) lists what we could not
settle without calling Amazon, and
[What the prototype cannot show](#what-the-prototype-cannot-show) lists
what stays unvalidated after the prototype has run.

## Client identity

Every call presents itself as the Amazon Games app for Windows.

- **Device type:** `A2UMVHOX7UP4V7`
- **App name:** `AGSLauncher for Windows`
- **App version:** `1.0.0`
- **Device model:** `Windows`
- **OS version:** `10.0.19044.0`
- **User-agent, the library:** `com.amazon.agslauncher.win/3.0.9202.1`

A sign-in belongs to a device: a serial number the client makes up, registered under the
device type above.

## Signing in

Signing in has two steps with the player's browser in between. Nothing is sent to Amazon in
the first.

### Starting a sign-in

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

After signing in, the browser lands on an `https://www.amazon.com/` address whose query has
`openid.oa2.authorization_code`. That value is the code. It is short-lived and works once.

The serial, client id and verifier are needed again to finish, so the caller keeps them until
then.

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

The answer is a JSON document. On success, under `response.success`:

| Field | Meaning |
|---|---|
| `tokens.bearer.access_token` | Sent on every other call |
| `tokens.bearer.refresh_token` | Renews the access token |
| `tokens.bearer.expires_in` | Seconds the access token lives, as text |
| `tokens.mac_dms.device_private_key`, `tokens.mac_dms.adp_token` | A second kind of credential for the device. No call in this page uses it |
| `extensions.customer_info.user_id` | The Amazon account's id |
| `extensions.customer_info.name`, `.given_name` | The account holder's name |
| `extensions.customer_info.home_region` | The account's region |
| `extensions.device_info.device_name` | The name Amazon gave the device, as the account's device list shows it |
| `extensions.device_info.device_serial_number`, `.device_type` | As sent |

The registration puts a device on the player's Amazon account, where the player can see and
remove it.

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

The answer has a new `access_token` and its `expires_in`. The refresh token stays the same.

### Signing out

```
POST https://api.amazon.com/auth/deregister
Authorization: bearer <access token>
Content-Type: application/json

{"requested_extensions": ["customer_info", "device_info"]}
```

This removes the device from the player's Amazon account and ends its tokens.

### A refused sign-in

A code Amazon does not accept, and a refresh token it no longer accepts, are answered with a
4xx status and a JSON document that says why.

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
  "keyId": "d5dc8b8b-86c8-4fc4-ae93-18c0def5314d",
  "hardwareHash": "<hash>"
}
```

`hardwareHash` is the SHA-256 of the device serial, in upper-case hexadecimal.

The answer has `entitlements`, a list, and `nextToken` when there is a further page. A further
page is the same request with that `nextToken`. The library is complete when an answer has no
`nextToken`.

An entitlement is one thing the account owns. Each has an `id` and a `product` with at least
`id` (of the shape `amzn1.adg.product.<uuid>`) and `title`.

An access token that has run out is answered with a 401 or a 403, not with a 200. An account
that owns nothing is answered with a 200 whose `entitlements` is an empty list.

`syncPoint` asks for only what changed since an earlier answer. What such an answer holds, and
whether it tells what the account no longer owns, is not known, and an account that owns
nothing cannot show it. The client does not offer it until an account can: the library call
always sends `null` and gets the whole library.

## Rate limits

Nothing is known about how fast these services may be called or how they say "slow down". The
client waits on a 429 and honours `Retry-After`.

## What the prototype cannot show

The prototype's account may own nothing, and the prototype checks only what Amazon answers at
once. These stay unvalidated until an account that owns enough has been used, or until Amazon
is seen doing them, and the client acts on them as
[ADR 0001](adr/0001-acting-on-what-the-prototype-could-not-see.md) says:

- What an entitlement holds, beyond what the page above says.
- How a further page is asked for, and that an answer without `nextToken` is the last.
- What a failed page looks like.
- What an access token that has run out gets on a library call. The prototype sends a token
  Amazon never issued, which is not the same.
- How long a refresh token lives.
- What a `syncPoint` answer holds.
- Rate limits.

## Not yet known

The prototype answers these.

**Signing in**

- Does the sign-in address work as written, and from a browser on another machine than the
  one that registers the device?
- Which Amazon sites can a player sign in on: only `amazon.com`, or their own country's?
- How long does the authorization code live?
- How long does the access token live, by `expires_in`? Does renewing ever give a new refresh
  token?
- What do a refused code and a refused refresh token look like: the status and the document?
- What does Amazon answer when it wants something from the player first, such as a
  confirmation by e-mail or a second factor? Does that happen in the browser only?

**The device**

- What does the player's Amazon account show for the device, and where?
- Does a `device_name` sent with the registration become the name shown, or does Amazon
  choose it?
- Does signing out remove the device from the account? What does the answer look like when
  it does, and when Amazon refuses?
- Does a sign-in whose device the player removed at Amazon fail like a refused refresh token?
- Does registering a second device for the same account disturb the first?

**The identity**

- Which of the identity values does Amazon check? Does a made-up app version or user-agent
  get refused?
- What are `clientId` and `keyId` in the library request, and are they the same for everyone?
- Is `hardwareHash` checked against anything?

**The library**

- What does an account that owns nothing answer?
- What does each entitlement and its product hold, in full? What tells a game from DLC and
  from anything else an account can own?
- Is anything about the product in the player's language or country, and can the caller
  choose which?
- What does an access token Amazon never issued get: a status, a document, or an empty list?
- Is there anything else the app's services tell about the account or what it owns?

**Limits**

- Does anything in an answer speak of a limit?

# go-amazongames

A Go library for reading a player's Amazon Games account: signing in and listing the games
the account owns.

It is unofficial. It is not affiliated with, endorsed by or supported by Amazon, and the
services it talks to are not a public API: Amazon can change them without notice.

## Status

Early. `docs/amazon-games-services.md` describes how the services work, checked against
Amazon as far as an account that owns nothing allows, and the client is written from it. So
far it signs in and renews a sign-in. Reading the library and signing out are next.

Until a `v1`, any release may change the interface.

## Scope

The client signs in through Amazon's own sign-in page, which registers a device on the
player's Amazon account, renews that sign-in, reads what the account owns, and signs out,
which deregisters the device. It changes nothing else at Amazon. It does not cover Luna, and
it does not claim offers or install, launch or update games.

It keeps nothing between calls: the caller holds the sign-in, supplies the HTTP client, and
decides what to store and where.

## Origin

go-amazongames was first written for [Nexorious](https://github.com/drzero42/nexorious), a
self-hosted game collection manager, and does not depend on it.

## Licence

MIT. See [LICENSE](LICENSE).

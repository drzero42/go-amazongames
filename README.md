# go-amazongames

A Go library for reading a player's Amazon Games account: signing in and listing the games
the account owns.

It is unofficial. It is not affiliated with, endorsed by or supported by Amazon, and the
services it talks to are not a public API: Amazon can change them without notice.

## Status

Early. `docs/amazon-games-services.md` describes how the services work, checked against
Amazon with an account that owns nothing and with a library of 261 games, and the client is
written from it. It signs in, renews a sign-in, reads the library, reads what
changed in it since a date and signs out.

Until a `v1`, any release may change the interface.

## Scope

The client signs in through Amazon's own sign-in page, which registers a device on the
player's Amazon account, renews that sign-in, reads what the account owns, and signs out,
which deregisters the device. It changes nothing else at Amazon. It does not cover Luna, and
it does not claim offers or install, launch or update games.

It keeps nothing between calls: the caller holds the sign-in, supplies the HTTP client, and
decides what to store and where.

## Checking it against your own account

The client has been tried with an account that owns nothing and with one library of 261
games. `librarycheck` is a small program that shows how Amazon answers your account:

    go run github.com/drzero42/go-amazongames/cmd/librarycheck@latest

It asks you to sign in to Amazon once in a browser, reads your library, signs out again and
prints a report. It talks to Amazon only and writes nothing to disk. The report holds counts,
field names and HTTP statuses, and no title, id, token or date, so it can be posted as it is.
Read `cmd/librarycheck` before you run it: it is three short files.

## Origin

go-amazongames was first written for [Nexorious](https://github.com/drzero42/nexorious), a
self-hosted game collection manager, and does not depend on it.

## Licence

MIT. See [LICENSE](LICENSE).

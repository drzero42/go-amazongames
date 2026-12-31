# Changelog

## 0.3.0 (2026-12-31)

### Summary

The client can now ask Amazon what changed in a library since a date, where before it could
only read the whole library.

`ChangedSince` takes the date as a `time.Time` and returns the entitlements Amazon lists as
changed since then. It reads every page with the rules `Library` has, and returns every page
or an error. It does not stand in for the library: whether Amazon lists what an account no
longer owns is not known, so a caller that removes what is gone must still read the whole
library.

* `Entitlement` has a new `State` field, filled from Amazon's `state`. It is `LIVE` on every
  entitlement seen so far.
* A date less than a second after the start of 1970 is refused without being sent, since
  Amazon answers 0 with the whole library. A `time.Time` that was never set is such a date.
* `Library` is unchanged.

## What's Changed
* feat: read what changed in a library since a date by @drzero42 in https://github.com/drzero42/go-amazongames/pull/21


**Full Changelog**: https://github.com/drzero42/go-amazongames/compare/v0.2.1...v0.3.0

## 0.2.1 (2026-12-31)

### Summary

A library with games in it has now been read with the client: 261 of them, across six pages. The client read it correctly, so this release changes no call. Thanks to @Ashkaan, who ran `librarycheck` against his account and posted the report.

`docs/amazon-games-services.md` now says what that run showed, and `librarycheck` no longer prints the host of every address it finds.

* The description lists every field of an entitlement and its product, and marks paging as seen: a page names the next one, and the last one names none.
* A product's id is `amzn1.adg.product.<uuid>` for most products and a bare uuid for some. The client takes both, as it did.
* A `syncPoint` counts seconds, and a number too large gets the whole library. The client does not offer a call for it yet.
* Amazon does not check the `hardwareHash`, also not for an account that owns games.
* `librarycheck` prints an address's host only when a field has few hosts. A field such as a game's own website otherwise said which games the account owns.

## What's Changed
* fix: print a website's host only when a field has few of them by @drzero42 in https://github.com/drzero42/go-amazongames/pull/19


**Full Changelog**: https://github.com/drzero42/go-amazongames/compare/v0.2.0...v0.2.1

## 0.2.0 (2026-12-30)

### Summary

This release adds no call to the client. It adds `librarycheck`, a small program that shows how Amazon answers an account that owns games, which is what the client has not yet been tried with.

Anyone with an Amazon Games library can run it with `go run github.com/drzero42/go-amazongames/cmd/librarycheck@v0.2.0`. It asks for one sign-in in a browser, reads the library, signs out again and prints a report that can be posted as it is. It talks to Amazon only and writes nothing to disk.

* The report holds counts, the number of pages, the names of the fields and HTTP headers Amazon sends, and HTTP statuses. It prints a value only for a field with few different values, and says what any other value looks like, such as "a date and time". It holds no title, id, token or date.
* The program registers a device named "go-amazongames probe" on the account and removes it before it ends, also when the library could not be read or the run is interrupted.
* It also asks what changed since a few dates, which is what a `syncPoint` is for, and asks one page with a wrong `hardwareHash`. Both are things only an account that owns something can show.

## What's Changed
* feat: add librarycheck, a program that checks the client against a real library by @drzero42 in https://github.com/drzero42/go-amazongames/pull/17


**Full Changelog**: https://github.com/drzero42/go-amazongames/compare/v0.1.0...v0.2.0

## 0.1.0 (2026-12-30)

### Summary

This is the first release of go-amazongames, an unofficial Go client for the services behind the Amazon Games app. It signs a player in, keeps the sign-in alive, reads the library of what the account owns, and signs out again.

The client keeps nothing between calls: your program holds the sign-in and passes it to every call, and it supplies the `*http.Client`. Everything was run against Amazon with an account that owns nothing, so what an entitlement holds and how a library of more than one page is read have not been seen yet. If Amazon answers differently from what the client expects, the call fails with an error; it never returns part of a library.

* Signing in takes two steps, because the player signs in at Amazon in a browser: `StartSignIn` gives the address to open, and `SignIn` finishes with the code from the address the browser ends on, which `AuthorizationCode` picks out. Signing in registers a device on the player's Amazon account, and `WithDeviceName` names it.
* `Renew` gets a new access token, and `Fresh` renews only when the token is about to run out. No other call renews: store the sign-in they return.
* `Library` returns every entitlement with its id, its product's id and title, and Amazon's whole record in `Raw`.
* `SignOut` deregisters the device. Amazon takes a moment to end its tokens.
* Errors can be tested with `errors.Is`: `ErrSignInAgain` when the player must sign in again, `ErrUnauthorized`, `ErrRateLimited`, `ErrUnreachable`, `ErrCodeRefused`, `ErrNoCode` and `ErrUnexpectedAnswer`. `*Error` carries Amazon's status and code.
* The client waits when Amazon answers 429, and `WithPace` and `WithRateLimitPatience` set how fast it calls and how long it waits. `WithIdentity` and `WithEndpoints` replace the app identity and the addresses, should Amazon change them.
* `docs/amazon-games-services.md` describes how Amazon's services behave, with a mark on each statement Amazon was seen to confirm.

## What's Changed
* docs: describe Amazon's services and record acting on what the prototype could not see by @drzero42 in https://github.com/drzero42/go-amazongames/pull/2
* docs: add the glossary and record what the client expects of an expired access token by @drzero42 in https://github.com/drzero42/go-amazongames/pull/6
* docs: mark the description with what the prototype saw Amazon do by @drzero42 in https://github.com/drzero42/go-amazongames/pull/10
* feat: add the client, signing in and renewing by @drzero42 in https://github.com/drzero42/go-amazongames/pull/11
* feat: add the library by @drzero42 in https://github.com/drzero42/go-amazongames/pull/14
* feat: add signing out by @drzero42 in https://github.com/drzero42/go-amazongames/pull/13
* docs: record what Amazon answers a syncPoint and when a signed-out device's tokens end by @drzero42 in https://github.com/drzero42/go-amazongames/pull/15

## New Contributors
* @drzero42 made their first contribution in https://github.com/drzero42/go-amazongames/pull/2

**Full Changelog**: https://github.com/drzero42/go-amazongames/commits/v0.1.0

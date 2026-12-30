# AGENTS.md

go-amazongames is a Go library for reading a player's Amazon Games account: signing in and
listing what the account owns. This file calls the library's code the client. It is
unofficial, and Amazon's services are not a public API. What it should do first is in issue #1.

## Order of work

1. **The description.** `docs/amazon-games-services.md` says how Amazon's services work. The
   client is written from it and from nothing else.
2. **The prototype.** A throwaway program under `prototype/` that calls Amazon and checks the
   description, statement by statement. A statement Amazon confirms is marked
   `[validated YYYY-MM-DD]`; one Amazon contradicts is corrected, then marked.
3. **The client.** It relies on validated statements. When Amazon turns out to behave
   differently, correct the description first, then the code.

The prototype's account may own nothing, or too little to fill one page of a library, and the
prototype checks only what Amazon answers at once: it does not wait for a token to run out.
What it therefore cannot show (what an entitlement holds, how a further page is asked for, what
a failed page looks like, what an expired access token gets, rate limits) is stated in the
description as not validated, and the client acts on it all the same. It then refuses whatever it cannot read as a complete library,
and returns no library unless every page succeeded. Such a statement is validated and marked
as soon as an account makes that possible
(`docs/adr/0001-acting-on-what-the-prototype-could-not-see.md`).

Decisions a later reader would otherwise ask about are recorded under `docs/adr/`.

The prototype is deleted once the description is validated as far as the account allows. The
client never imports it and no code is carried over from it.

## The description and the code are ours

- The description states how Amazon behaves in our own words. What backs a statement is that
  the prototype has seen Amazon do it, so statements carry validation marks, not references.
- The code is written from the description. Nothing is ported or adapted from another client,
  request bodies included: write each request ourselves, for what the call returns.

## Design rules

- **Amazon's data as Amazon gives it.** The client gives Amazon's data Go names and types. It
  does not filter, merge or reinterpret it: what to make of the data is the caller's.
- **The client covers what Amazon offers, and the caller chooses.** Nothing the Amazon Games
  app's services can tell us is left out of the client because nobody has asked for it yet. A
  call fetches and returns what the caller asked for and no more. Where more information costs
  more requests to Amazon, it is a separate call or an explicit choice, never something a
  broader call does on its own.
- **The app identity can be replaced.** The device type, app name, version and user-agents in
  the description are defaults a caller can override, so a caller can ride out a change at
  Amazon without waiting for a release.
- **The caller names the device.** Signing in registers a device on the player's Amazon
  account. If Amazon accepts a name for it, the name is the caller's choice, and the default is
  the one the description records as the Amazon Games app's own.
- **No state between calls.** No files, no database, no package-level variables. The caller
  holds what a sign-in in progress needs between starting and finishing it, and passes the
  sign-in in to every call. A call never renews the sign-in on its own: only the calls made
  for renewing do, and the caller gets the new sign-in back and stores it.
- **The caller supplies the `*http.Client`.** The client adds no transport of its own and
  writes to no global logger.
- **The client paces, the caller budgets.** How fast Amazon may be called, and waiting when
  Amazon says to try again later, is the client's. How long to keep trying is the caller's,
  through the `context` and options. A refused sign-in and a rate limit reach the caller as
  typed errors it can test with `errors.Is` or `errors.As`.
- **Connections are reused.** All calls made with one client go through the HTTP client the
  caller supplied.
- **No caller in the code.** Nothing is imported from, named after or shaped for one caller.
- **Scope.** The Amazon Games app's services: signing in, renewing a sign-in, signing out, the
  account, what the account owns, and whatever else of that kind the description shows can be
  read. The client changes nothing at Amazon except registering and deregistering its own
  device. Not Luna, not claiming offers, not download manifests, and not installing, launching
  or updating games.
- **Go version.** `go.mod` names the oldest Go release still supported, not the newest.
- **Versions.** `v0.x` tags, free to change the interface, until the interface has proved
  itself in use.

## Working here

| Task | Command |
|---|---|
| Build | `go build ./...` |
| Test | `go test ./...` |
| One test | `go test -run TestName -v ./...` |
| Lint | `golangci-lint run` |

`devenv shell` gives the tools (Go, golangci-lint, jq). Launch Claude Code from inside it:
without them on `PATH` the hooks silently do nothing.

- **Each edit** (`.claude/hooks/post-edit.sh`): `gofmt` and `golangci-lint` on the Go package.
  Fix what it reports.
- **Turn end** (`.claude/hooks/stop-check.sh`): `go build` and `go vet` when Go files changed.
- **`git push`** (devenv pre-push): lint and the tests. This is the hard gate.
- **CI** runs the tests with the race detector, on the oldest supported Go and the newest, the linter and
  `govulncheck`. `CI Gate` is the required check: keep it green and reporting when editing
  `.github/workflows/test.yaml`.

Every change lands through a pull request, squash-merged, and only when the user says to
merge. The PR title becomes the commit, so write it as a Conventional Commit: release-please
cuts releases from them (`feat:` and `fix:` release; `chore:`, `docs:`, `ci:`, `refactor:` and
`test:` do not). Before `v1` a breaking change (`feat!:`) raises the minor version.

Cutting a release, its hand-written summary, overrides, 1.0.0: `docs/agents/releasing.md`. Read it
before touching the release PR.

## Secrets

A sign-in is a secret: its tokens, the device's private key and its serial number. The
prototype reads and writes sign-ins only under `.local/`, which is ignored by git. Never paste
a token, an authorization code, a device serial or an account id into a file that is
committed, an issue or a commit message. Nothing that tells whose account the prototype used
goes into one either.

The device type and app identity in the description are not a player's secret: they identify
Amazon's own app, and signing in needs them.

## Tests

Test against an `httptest` server that answers as the description says Amazon does. No test
calls Amazon.

## Agent skills

### Issue tracker

Issues live in GitHub Issues on `drzero42/go-amazongames`, through the `gh` CLI. See
`docs/agents/issue-tracker.md`.

### Triage labels

The five default triage labels, each named after its role. See `docs/agents/triage-labels.md`.

### Domain docs

Single-context: one `GLOSSARY.md` at the repo root and ADRs under `docs/adr/`, both created
when there is something to write. See `docs/agents/domain.md`.

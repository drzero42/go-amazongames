# Acting on what the prototype could not see

The client is written from statements the prototype has seen Amazon confirm. The prototype's
account is one a player can have for free. It may own nothing, and it will not own enough to
fill one page of a library. So the prototype cannot see what an entitlement holds, how a
further page is asked for, what a failed page looks like, or a rate limit.

We decided that the client acts on these statements unvalidated, and is built so that a wrong
one fails a call instead of returning a wrong library:

- Every page's HTTP status is checked before the page is read.
- A page that cannot be read as the description says, or an entitlement without a product id,
  fails the call.
- No library is returned unless every page succeeded. A caller that removes what a library no
  longer lists must never be given part of one.
- The client waits on a 429 and honours `Retry-After`, and acts on nothing else said about
  limits.

Each statement is validated, corrected if needed and marked as soon as an account makes that
possible.

## Considered options

- **Waiting for an account that owns enough.** Rejected: owning enough to page means buying
  or claiming more than fifty games, and nothing says when that could be done for free.
- **Leaving paging out until it is seen.** Rejected: a library of more than one page would
  then be returned as its first page, which is the wrong library, not a failed call.

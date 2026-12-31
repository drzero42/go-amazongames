# Acting on what the prototype could not see

The client is written from statements the prototype has seen Amazon confirm. The prototype's
account is one a player can have for free. It may own nothing, and it will not own enough to
fill one page of a library. So the prototype cannot see what an entitlement holds, how a
further page is asked for, what a failed page looks like, or a rate limit.

The prototype also checks only what Amazon answers at once. Seeing what an expired access
token gets on a library call means waiting out a token's life, and we chose not to: a token
Amazon never issued can be sent at once, but it is not the same thing as one that ran out.

We decided that the client acts on these statements unvalidated, and is built so that a wrong
one fails a call instead of returning a wrong library:

- Every page's HTTP status is checked before the page is read.
- A page that cannot be read as the description says, or an entitlement without a product id,
  fails the call.
- No library is returned unless every page succeeded. A caller that removes what a library no
  longer lists must never be given part of one.
- The client waits on a 429 and honours `Retry-After`, and acts on nothing else said about
  limits.
- A library call given a sign-in whose access token has run out by the sign-in's own expiry
  time is refused without being sent. A 401 or a 403 on a page means the access token is not
  accepted, and any other status but 200 fails the call.
- An answer with no `entitlements` list fails the call. Only a list that is there and empty,
  in an answer with no `nextToken`, is an account that owns nothing.

Each statement is validated, corrected if needed and marked as soon as an account makes that
possible.

On 2026-12-31 an account that owns 261 things made that possible for the entitlements and the
paging (issue #16). Amazon did as the client expected, and the checks stay as they are. A
failed page, an access token that has run out and a rate limit have still not been seen.

## Considered options

- **Waiting for an account that owns enough.** Rejected: owning enough to page means buying
  or claiming more than fifty games, and nothing says when that could be done for free.
- **Waiting out a token's life to see an expired one refused.** Rejected: with the checks
  above a wrong expectation fails a call, and can be corrected when it shows. It cannot empty
  a caller's collection.
- **Leaving paging out until it is seen.** Rejected: a library of more than one page would
  then be returned as its first page, which is the wrong library, not a failed call.

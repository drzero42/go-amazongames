# go-amazongames

The words this library uses for Amazon's services and for what the client gets back from them.

## Language

**Player**:
The person whose Amazon account is read.
_Avoid_: User, customer

**Caller**:
The program that uses this library on a player's behalf.
_Avoid_: User, consumer, application

**Client**:
This library's code, as opposed to the caller and to Amazon.
_Avoid_: SDK, wrapper

**Call**:
One thing a caller asks the client to do, however many requests to Amazon it takes. What a
caller builds out of calls, such as a sync, is the caller's and has no name here.
_Avoid_: Sync, operation, job

**Sign-in**:
The secret a caller stores for one player and passes to every call that reads the player's
account: the tokens, the device it belongs to and what Amazon said about the account when the
device was registered. The act is "signing in", never "a sign-in".
_Avoid_: Session, credentials, login, user data

**Pending sign-in**:
The values a caller keeps between starting to sign in and finishing it. It is not a sign-in:
no call accepts it except the one that finishes signing in.
_Avoid_: Login, attempt, sign-in in progress

**Device**:
The entry on the player's Amazon account that a sign-in belongs to, made by signing in and
removed by signing out.
_Avoid_: Registration, client, installation

**Entitlement**:
Amazon's record of one thing the account owns.
_Avoid_: Game, purchase, licence

**Library**:
Every entitlement of one account. Some of the entitlements are not a library.
_Avoid_: Collection, games list, entitlements page

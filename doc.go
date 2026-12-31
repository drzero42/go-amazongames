// Package amazongames is a client for the Amazon Games services that hold a
// player's library: signing in and listing what an account owns.
//
// It is unofficial and the services are not a public API. How they behave is
// described in docs/amazon-games-services.md, which the client is written
// from.
//
// A [Client] keeps nothing about a player. Signing in takes two calls with
// the player's browser in between, and the caller holds what is needed from
// one to the other:
//
//	client, err := amazongames.New(http.DefaultClient)
//	pending, address := client.StartSignIn()
//	// The player opens address, signs in, and pastes the address the
//	// browser lands on.
//	code, err := amazongames.AuthorizationCode(pasted)
//	signIn, err := client.SignIn(ctx, pending, code)
//
// Signing in registers a device on the player's Amazon account. The caller
// stores the [SignIn], which is a secret, and passes it to every call. No
// call renews it but [Client.Renew] and [Client.Fresh], which return the
// sign-in to store in its place.
//
// The library is every entitlement of the account, or an error: never part
// of one.
//
//	signIn, renewed, err := client.Fresh(ctx, signIn)
//	// Store signIn when renewed is true.
//	library, err := client.Library(ctx, signIn)
//
// [Client.ChangedSince] returns only the entitlements Amazon lists as changed
// since a date. It is not known to tell what the account no longer owns.
//
// [Client.SignOut] deregisters the device, which ends the sign-in.
//
// What goes wrong is told apart with [errors.Is]: see the Err constants.
package amazongames

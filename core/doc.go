// Package core is what every service package of the Origin Cloud SDK
// shares: credentials, endpoints, retries, errors, long-running operations
// and read-your-writes.
//
// A program creates one [Client] and hands it to the clients of the
// services it uses:
//
//	client, err := core.NewClient(ctx)
//	if err != nil {
//		return err
//	}
//	volumes := pvsv1beta1.NewVolumeClient(client)
//
// # Credentials
//
// Unless [WithCredentials] names them, [NewClient] takes the first of:
//
//  1. ORIGINCLOUD_ACCESS_TOKEN: an access token, sent as it is.
//  2. ORIGINCLOUD_CREDENTIALS_FILE: the path of a service account key's
//     credentials file, the file creating the key returned. An assertion
//     signed with its key is exchanged at the security token service for
//     the account's access tokens as they expire. See
//     [ServiceAccountKeyCredentials]; [CredentialsFromFile] and
//     [CredentialsFromJSON] read a file the environment doesn't name.
//  3. A CI job's OIDC token, exchanged at the security token service for a
//     workload service account's access tokens as they expire: the token in
//     the file ORIGINCLOUD_OIDC_TOKEN_FILE names, read again at every
//     exchange; or else the token ORIGINCLOUD_OIDC_TOKEN holds, such as the
//     one GitLab CI sets for a job's id_tokens, which can't be renewed and
//     so serves until it expires; or else the workload identity token of an
//     HCP Terraform run, TFC_WORKLOAD_IDENTITY_TOKEN, or the one a tagged
//     audience sets, TFC_WORKLOAD_IDENTITY_TOKEN_<tag>, when
//     ORIGINCLOUD_TFC_WORKLOAD_IDENTITY_TAG names the tag; or else, in a GitHub Actions job with
//     `permissions: id-token: write`, the job's.
//     ORIGINCLOUD_OIDC_DISABLED=true leaves this step out;
//     ORIGINCLOUD_STS_ENDPOINT asks another service than [STSEndpoint], and
//     ORIGINCLOUD_OIDC_AUDIENCE asks GitHub for another audience than
//     [OIDCAudience]. See [FederatedCredentials].
//  4. The session the origin CLI stored at its last login (origin id login).
//  5. The instance's metadata service, on an instance that runs as a
//     service account: the account's access tokens, fetched as they
//     expire. ORIGINCLOUD_METADATA_DISABLED=true leaves this step out;
//     ORIGINCLOUD_METADATA_ENDPOINT asks another address than
//     [MetadataEndpoint].
//
// # Impersonation
//
// ORIGINCLOUD_IMPERSONATE_SERVICE_ACCOUNT, or [WithImpersonateServiceAccount],
// names a service account by its full name for the client to act as: the
// token of its credentials, a person's, is exchanged at the security token
// service for the account's, renewed before it expires. The person needs
// iam.service_account.get_access_token on the account (the role
// roles/iam.service-account-token-creator). A refused exchange is an error
// naming the account, never a call with the person's own token. See
// [ImpersonatedCredentials]; [Impersonate] wraps any credentials.
//
// # Endpoints
//
// Every service answers at {service}.origincloudapis.eu, which serves every
// resource wherever it lives. [WithRegion], or ORIGINCLOUD_REGION, picks a
// region's front door instead, {service}.{region}.origincloudapis.eu, for
// the services that have regional ones.
//
// # Retries
//
// A call the API answers as retryable is sent again, after the delay the
// answer asks for or a growing one, as long as sending it again is safe: a
// read, or a mutation with a request id. The client fills in a mutation's
// request id when it is empty, so that a retry can't apply it twice.
//
// # Read-your-writes
//
// The API answers reads from replicas that can be a moment behind a write
// that just succeeded. The client keeps the consistency token each mutation
// and each finished operation answers with, and sends it with every later
// call, so that a read through the same client always shows the client's
// own writes.
//
// One token per client is what a program usually wants. Use a [TokenScope]
// instead where the token belongs to something narrower than the client,
// above all a program that keeps a token per object from one process to the
// next, such as per resource between two runs: the objects share a client
// and are handled concurrently, so [Client.SetConsistencyToken] before a
// call would race. Give each object's calls a scope of their own:
//
//	scope := new(core.TokenScope)
//	scope.SetToken(stored) // empty for an object without one
//	volume, err := volumes.GetVolume(core.WithTokenScope(ctx, scope), req)
//	stored = scope.Token() // keep it for the next process
//
// Calls with a scope neither present nor change the client's token, so a
// read without the scope may not show a write made with it.
//
// # Errors
//
// A call the API refuses returns an [*Error]: branch on its Reason. Its
// Metadata carries what the API adds to the Reason, such as the name of the
// resource a CONFLICT is about:
//
//	var apiErr *core.Error
//	if errors.As(err, &apiErr) && apiErr.Reason == "CONFLICT" {
//		log.Printf("refused: %s already exists", apiErr.Metadata["serviceAccountKey"])
//	}
package core

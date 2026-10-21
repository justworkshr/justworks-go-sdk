# Live release acceptance

CI uses fabricated API/OAuth fixtures. Run these checks on the exact candidate
with a dedicated synthetic company and registered app before public release.
Record sanitized outcomes and request IDs in the release review; keep credentials,
callback URLs, payloads and PTO reports out of CI artifacts and public issues.

## Platform stores

On each promised platform, enable its native store, then explicitly run:

```sh
JUSTWORKS_TEST_KEYRING=1 go test -run '^TestPlatformCredentialStoreAcceptance$' -v .
```

PowerShell: `$env:JUSTWORKS_TEST_KEYRING='1'`, then run the Go test command above.
The probe creates and removes a unique **synthetic** vault entry; it never reads
an existing company connection. It verifies save/load, pending rotation and reset.
Linux needs a working session bus/Secret Service. macOS/Windows prompts may require
user interaction; backend prompts cannot always be interrupted by Go contexts.
The normal CI suite skips this probe. Test locked/unavailable stores separately:
errors must surface with no plaintext fallback.

## Admin journey

1. Configure `company.basic:read time_off:read` on the staging app in the portal.
   Set app ID/secret, exact registered loopback redirect and a unique connection
   ID; leave SDK scopes unset. Verify that consent with no `scope` parameter uses
   the registered-app permissions. Use the default OS store and keep app
   configuration separate from tokens. Live default-scope behavior still needs
   server acceptance; fixture tests cannot establish it.
2. Run `go run ./cmd/jw doctor`. It sends no credentials and compares metadata
   and the exact public contract hash. Staging can lead/lag production: resolve
   meaningful contract differences before acceptance; this is not an auth test.
3. Run `go run ./cmd/jw reset`, then `go run ./examples/pto-report`. The first
   resource call must open consent without an application-side login call. Verify
   the intended synthetic company in consent and via `Company.Get`'s ID (never
   rely on `ConnectionID` alone). Reports go to stdout; consent goes to stderr.
4. Repeat: valid credentials must reuse the stored connection. Exercise expiry
   and concurrent refresh; rotating replacements must be persisted before use.
5. Test rejected consent and canceled/blocked callbacks. Retry the script after
   consent fails; no partial grant or leaked listener should remain. Test manual
   URL consent when the automatic browser opener is unavailable.
6. Reset only tokens and repeat first use with the same app configuration.
   Revoke the grant in the portal: resource 401/403 must be actionable and must
   not replay the call or loop consent. Explicit `jw login` reconnects. Invalid
   refresh may begin one new interactive authorization.
7. Set `JUSTWORKS_INTERACTIVE=false`. A missing/revoked/uncertain grant must return
   an actionable error and must not open a browser. A valid connection should work.

Separately establish a new connection with `JUSTWORKS_SCOPES='time_off:read'` and
verify an explicit subset on consent and the PTO report. This grant need not
permit `Company.Get`; verify the intended synthetic company in consent.

Provision enough synthetic records to exercise more than one page. Compare page
calls and iteration with the same filters, including next-month PTO dates. Verify
break/cancellation stops work. Complete a pilot from a clean external module using
the reviewed commit, then repeat from the approved real tag after publication.

## Write and partner journeys

Use a synthetic member with a known **nonempty** job title. Add `member:write` and
required read scopes, explicitly reconnect for changed consent, then:

```go
before, err := client.Members.Get(ctx, syntheticMemberID)
if err != nil { return err }
if before.Data.JobTitle == nil || *before.Data.JobTitle == "" {
    return fmt.Errorf("acceptance needs a preconfigured synthetic job title")
}
_, err = client.Members.Update(ctx, syntheticMemberID,
    justworks.UpdateMemberByIDRequest{JobTitle: justworks.Ptr("SDK acceptance")})
if err != nil { return err } // investigate an uncertain write; do not blindly retry
// Read back and verify the change, then restore the saved title once and verify.
_, err = client.Members.Update(ctx, syntheticMemberID,
    justworks.UpdateMemberByIDRequest{JobTitle: before.Data.JobTitle})
```

Restore even if a later assertion fails, using a fresh bounded context when needed.
Stop concurrent editors of this synthetic member during the test. This avoids
changing real employee data or leaving an approval/decline with no original-state
restore operation. Also verify PTO approve/decline returns the authoritative
request on dedicated disposable fixtures; review notes have visibility semantics.

For a partner, exercise the app's protected server-side session, one-time callback
consumption, company-bound provider/store, serialized refresh and revoke. No SDK
browser/store side effects may occur. Test cross-company/environment isolation and
the application's distributed coordination, not just SDK helper methods.

Company API keys require independent backend availability and authenticated GET
acceptance. Do not infer availability from fixture coverage; an approved OAuth-only
preview must disclose this limitation.

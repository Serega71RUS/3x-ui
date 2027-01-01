# Graceful outbound rotation (experimental)

Lab only. Both features are opt-in. No database migration or changes to Xray-core are required. The server and consumer can be configured independently. Use a dedicated test client and subscription. Do not repurpose the current default outbound.

## Export on the donor

Open Xray > Balancers > Graceful rotation as an administrator. Choose Add export rule. Select a VLESS XHTTP REALITY inbound and a dedicated client from its list. Enable the rule and save. Repeat for other inbound/client pairs. A client on two inbounds needs one rule per inbound. Use separate subscription IDs for independent pools. Keep the node rotation switch off on a donor-only panel.

Each row can be disabled or removed independently. Either action restores ordinary link generation for that pair on the next subscription fetch. This may change the downstream pool, so redirect its traffic before removing variants. Existing single-pair settings load as the first enabled rule. By default the raw VLESS XHTTP REALITY link generator emits up to three normal links with the same account. Enable **All SNI names** per export to include every distinct configured name. SNI and nonempty hexadecimal ShortID sets are sorted and deduplicated. The selected names are paired with IDs in order, wrapping when fewer IDs are available. At least two names and one valid ID are required. The links use stable remarks such as `rotation-7-1`. Reordering the same list does not change the pool. Changes to membership can replace existing variants.

Use the basic raw export without external proxies or host overrides. With no opt-in, a different client, or insufficient variants, the usual generator remains in effect. This is not a new format for JSON or Clash. The intended consumer is a dedicated node that may receive multiple allowed pairs.

## Expanding an existing pool

Upgrade the consumer before enabling all names on the donor. Earlier consumers reject more than three routes. Check the displayed count and available memory. All variants stay loaded in Xray, so a timer tick never needs to remove an existing handler. The existing subscription limits still apply (8 MiB and 2,000 parsed outbounds per subscription). After enabling the option, refresh the subscription and verify the imported count before routing traffic. The first three links remain unchanged when expanding a fixed list. Shrinking the pool or changing its membership can affect live traffic.

## Consumer

Import into a new subscription with a dedicated prefix such as `lab`. Verify the generated tags before routing traffic. Create a balancer such as `rotate-lab` with a single selector `lab-rotation-7-` and route only the test inbound to that balancer. Exclude unrelated routes and the default outbound. Check the underlying strategy and fallback independently. Until the first successful override, the balancer uses its existing strategy.

In the consumer panel, open the same dialog. Leave the export fields empty on a consumer-only node. Select the dedicated balancer, set an interval of 1–1440 minutes (default 30), and enter an HTTPS URL under your control returning 2xx without redirects. Omit credentials, query strings and fragments. Enable rotation and save. Use the manual button to check the saved configuration.

Settings are stored in the panel database. Each card has its own enabled flag, interval, HTTPS probe and manual action. Add a card for every additional saved balancer. Use distinct tags and dedicated, non-overlapping selectors. Each pool should consume its own dedicated donor subscription. Removing a card stops future rotations and leaves the Xray balancer and its current override in place.

The scheduler checks once per minute. The first check after startup or a policy change starts a fresh interval. A manual attempt restarts only that balancer's interval. Editing an unrelated card does not reset other timers. Attempts for the same tag cannot overlap. Due balancers run sequentially within a scheduler tick to limit temporary Xray processes. A failed pool is reported by tag and the remaining pools are still attempted.

The admin API supports GET and POST at `/panel/api/xray/rotation`. POST accepts a form field named `settings` containing the full JSON object. POST to `/panel/api/xray/rotation/now` with the form field `balancer` runs only that saved tag. Omitting the tag runs the first card for compatibility. Unknown or disabled tags are rejected.

GET `/panel/api/xray/rotation/exports` lists eligible inbounds with their IDs, remarks, variant counts and enabled client emails. It requires administrator access. The first export, when enabled, uses `exportInbound`, `exportEmail` and optional `exportAllSNI`. Other rows go into `additionalExports` as objects with `inbound`, `email` and `enabled`, plus optional `allSNI`. Both all-name flags default to false. If the first row is disabled, use zero and an empty string for the legacy pair and put all rows in the array. Omission preserves the array, and an explicit empty array clears it. Duplicate inbound/email pairs are rejected.

The first balancer card uses the original top-level fields. The optional `additional` array contains entries with `enabled`, `balancer`, `minutes` and `probeURL`. Omitting the array preserves existing additional cards. Sending an empty array removes them. Duplicate tags are rejected, including disabled entries.

```json
{"exportInbound":0,"exportEmail":"","enabled":true,"balancer":"rotate-lab","minutes":30,"probeURL":"https://example.org/health"}
```

Each attempt validates the current pool, walks numbered tags in numeric order after the current override (lexical order for mixed tag formats), and probes alternatives through the panel's temporary Xray tester in real mode. The process, config snapshot and current override must still match after probing. The job sets and reads back the override. Each attempt probes at most three alternatives. If all fail, the current route stays selected and the next attempt resumes after the last failed candidate. The cursor is local to the balancer and resets on restart or policy changes. An unconfirmed write requires checking the live core. The job does not issue outbound removal commands.

The cron job takes ownership of each enabled balancer. Manual selections within the pool are subject to rotation on the next tick. A target outside the pool pauses switching. Disabling the job does not clear an already applied override. The normal panel restart and config reconciliation rules still apply. Avoid removing pool members while traffic is live. A real subscription change, revocation, core restart or network outage may still interrupt sessions.

## Monitoring

Open **Xray > Balancer > Balancer settings > Graceful rotation > Monitoring** on the consumer. Pick a saved balancer. Monitoring uses the running core's override for new connections. If there is no override, Xray's strategy selects a route. Existing sessions can still use other routes. The next attempt is the scheduler's due time. It can start on the next minute tick. Times are shown in the browser's local time zone.

The routes table shows SNI, ShortID, the latest observed HTTPS result with its timestamp and elapsed time, and cumulative bytes per outbound tag from panel accounting. A dash indicates missing or disabled counters. Reusing an outbound tag may carry its totals over to a different SNI. A successful probe describes a past check. Unchecked routes have no availability result. Neither traffic totals nor successful checks prove that an individual session stayed open.

The panel database retains the latest 100 events and cumulative switch counters per balancer tag across restarts. Reusing the same balancer tag reuses that history. Changing the probe URL hides results from the old URL. **Check** probes one saved route, even when excluded, and records the result without switching, counting a rotation or changing the timer.

**Exclude** skips a tag and SNI pair in future rotation attempts. At least two eligible routes must remain. The current override stays in place until a successful switch. Exclusion does not change the underlying Xray strategy or prevent selection outside this scheduler. **Restore** returns a route to the candidate list.

**Last 24 hours** sums minute-by-minute changes in panel counters since sampling started, limited to a rolling day. The first reading sets a baseline. A lower counter starts counting again from zero. Last traffic is the last observed increase, including any background activity. Disabled or missing counters can leave gaps.

The administrator-only GET endpoint `/panel/api/xray/rotation/status?balancer=rotate-lab` returns the saved balancer's snapshot. The monitoring view refreshes every 15 seconds while visible. This request never starts a probe, rotates a target or resets a counter. The response includes ShortIDs, so keep it private.

## Verification

Run the following in a Linux checkout with CGO and the toolchain from go.mod.

```sh
go test ./internal/sub ./internal/web/service -run '^TestRotation' -count=1
XRAY_E2E_BINARY=/absolute/path/to/xray go test ./internal/web/service -run '^TestRotationLive$' -v -count=1
```

The live test starts two loopback Xray processes, a local TLS target and an HTTP echo endpoint. It uses a synthetic subscription, SQLite and real HTTPS probes against a local test endpoint. It verifies that a failed first pool leaves its route unchanged while the second pool advances. It checks 100 switches across 50 SNI names and eight ShortIDs with a persistent TCP connection and fresh connections, ten unchanged refreshes and a failed rotation when three alternatives return 503. It does not exercise the scheduled timer, production HTTPS reachability or the browser UI. The exporter is tested separately. The live test is skipped when XRAY_E2E_BINARY is unset.

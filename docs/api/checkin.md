# Check-in

> **Index**: back to [API Reference](../api.md). This file is the Check-in trigger, logs & schedule domain split out of the pre-`docs/api/` `docs/api.md`.

## Checkin

### POST /api/checkin/trigger

Trigger manual check-in for enabled, active accounts. A failed account query returns HTTP 500. An empty result means the query succeeded with no eligible accounts.

### POST /api/checkin/trigger/{id}

Trigger manual check-in for a single account.

AnyRouter and New API accounts with a scoped dashboard PAT use
`GET /api/user/self` to verify the account, then `GET /api/user/checkin` to
read the site's `data.stats.checked_in_today` flag. An existing record skips
the POST. Only an explicit false permits a submission. Metapi checks the
status again even if the POST response was lost. Login alone never confirms
a check-in. A failed confirmation is recorded as `failed` with reason
`checkin_unconfirmed`. Check today's record at the site before retrying.
Relay API keys cannot check in.

For verified dashboard users, a concurrent check-in on another connection
to the same deployment and user returns `already_in_progress` in the same
server process. Only the submitting connection records a reward. A later
attempt reads the upstream daily status again.

### GET /api/checkin/accounts

Returns `{items,automatic,maxAttempts}` from the local database. Each row
identifies the site, account, credential class and check-in protocol.
`status` is one of `confirmed`, `due`, `pending`, `failed`, `auth`, `manual`,
`disabled`, `unsupported`, `running` or `unknown`. Times are Unix seconds.
Zero indicates no known time. `nextRun` is an estimate. A retry takes priority
over the normal schedule. The global switch suspends all automatic runs.

Only a successful status read establishes read access. Only a confirmed
submission establishes write access. History uses upstream dates and raw quota
units. Missing counters and missing monthly data stay null. The last three
observed calendar months are retained. Gaps are computed only for covered
dates since the account was added, through the day before observation.

### POST /api/checkin/reconcile/{id}

Reads the upstream profile and daily status without submitting or logging in.
A recovered claim updates the local timestamp and adds a single confirmation
without a second reward. Authentication failures pause automatic retries.
Resolve interactive verification at the upstream site. A failed status read
never grants permission to claim.

### POST /api/checkin/retry-failed

Runs only enabled accounts whose current daily state is `failed`. Returns
the trigger-all summary, including zero counts when no account matches.
Pending claims use read-only checks instead. Scheduled retries run after
15 and 60 minutes, with at most three rounds per day including the first.
AnyRouter uses UTC and other adapters use server local time for retry
budgets. Scheduled work stops at the day boundary. Manual actions remain
available. A change in credentials invalidates the previous snapshot.

A round reports account outcomes separately from completion of the job.
Failures and recoveries are grouped, unchanged incidents are suppressed,
and normal skipped accounts do not count as successful check-ins.

### GET /api/checkin/logs

List checkin execution logs.

### PUT /api/checkin/schedule

Update checkin schedule (cron, interval, or random-window mode). The handler keeps the legacy fields and `checkin_schedule_v2` mirror synchronized.

---

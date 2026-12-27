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

### GET /api/checkin/logs

List checkin execution logs.

### PUT /api/checkin/schedule

Update checkin schedule (cron, interval, or random-window mode). The handler keeps the legacy fields and `checkin_schedule_v2` mirror synchronized.

---

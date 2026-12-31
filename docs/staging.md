# AWS staging verification runbook

This runbook is the release gate for DynamoDB behavior on real AWS. DynamoDB
Local passes are necessary but not sufficient: the local emulator does not
reproduce Streams fan-out latency, GSI eventual consistency, `UpdateTable`
transitions, backup/restore timing, or CloudWatch capacity accounting.

## What the staging run verifies

1. Full `go test ./...` and the official PocketBase JS SDK suite against real
   DynamoDB tables created and deleted per test, with table/stream wait
   timeouts long enough for AWS (`DYNAMO_BASE_WAIT_TIMEOUT_SECONDS=300`).
2. Streams delivery with two consumer instances using distinct
   `DYNAMO_BASE_STREAM_INSTANCE_ID` scopes, checkpoint persistence, restart
   without replay and delete events.
3. GSI eventual consistency for `QueryAll` listings (`gsi1`) and the unindexed
   cascade-delete fallback, recording the observed visibility lag.
4. A staging service binary running the API workload: CRUD, indexed
   filter/sort, relation join + expand, unindexed scan and pagination latency.
5. CloudWatch table capacity/error metrics and alarms for throttles, errors,
   capacity and the custom EMF stream lag/error metrics.
6. PITR enablement plus an on-demand backup/restore (or PITR restore when
   `RESTORE_MODE=pitr`) into a fresh table. The restored table has streams
   disabled and contains stale checkpoints pointing at the old stream, so the
   restored-table test reopens it, re-enables Streams and consumes a new record.

## Staging test mode

Integration tests normally skip unless `DYNAMO_BASE_ENDPOINT` is set. Setting
`DYNAMO_BASE_AWS_STAGING=1` without an endpoint runs the same tests against
real AWS using the SDK default credential chain; staging-only probes are
enabled only in this mode. `DYNAMO_BASE_TEST_TABLE_PREFIX` prefixes every test
table so leftovers can be swept safely.

```bash
export AWS_REGION=us-east-1
export DYNAMO_BASE_AWS_STAGING=1
unset DYNAMO_BASE_ENDPOINT
export DYNAMO_BASE_WAIT_TIMEOUT_SECONDS=300
go test ./... -count=1 -timeout 30m
```

Tests create unique tables and call `DeleteTable` in `t.Cleanup`. The staging
script also sweeps any remaining tables under its run prefix.

## Running the script

Requirements: AWS CLI v2, Go, Python 3, curl, credentials allowed by
[`docs/staging-iam-policy.json`](staging-iam-policy.json). Never run against a
production account; the prefix must match `dbstg_[a-z0-9_]+` (matching the IAM policy
resources) and defaults to `dbstg_<UTC timestamp>`.

```bash
AWS_REGION=us-east-1 scripts/aws-staging.sh
```

Useful environment variables:

| Variable                        | Default                      | Purpose                                       |
|---------------------------------|------------------------------|-----------------------------------------------|
| `STAGING_ID` / `STAGING_PREFIX` | UTC timestamp / `dbstg_<id>` | Table and alarm prefix                        |
| `RUN_TESTS`                     | `1`                          | Run full Go/SDK suite against AWS             |
| `RUN_SERVICE`                   | `1`                          | Start binary, create alarms, run API workload |
| `RUN_BACKUP_DRILL`              | `1`                          | Enable PITR and run backup/restore drill      |
| `RESTORE_MODE`                  | `backup`                     | `backup` (on-demand backup/restore) or `pitr` |
| `CLOUDWATCH_WAIT_SECONDS`       | `90`                         | Wait before reading CloudWatch metrics        |
| `BACKUP_TIMEOUT_SECONDS`        | `1800`                       | Backup and restore polling timeout            |
| `STAGING_KEEP_RESOURCES`        | `0`                          | Keep tables/backups for inspection            |

Artifacts (`staging.log`, `go-test.log`, `measurements.json`,
`cloudwatch.txt`, `backup.txt`, `restore-test.log`, `service.log`) are written
under `.staging/<run-id>/` (ignored by git). The `EXIT` trap stops the service,
deletes alarms, backup, restored table, service table and any table under the
run prefix.

## IAM policies

- [`docs/staging-iam-runtime-policy.json`](staging-iam-runtime-policy.json):
  data-plane actions (`GetItem`, `PutItem`, `DeleteItem`, `ConditionCheckItem`,
  `Query`, `Scan`, `BatchGetItem`, `BatchWriteItem`, `DescribeTable`), TTL and
  PITR setup/metadata (`DescribeTimeToLive`, `UpdateTimeToLive`,
  `DescribeContinuousBackups`, `UpdateContinuousBackups`, `ListBackups`) and
  Streams (`DescribeStream`, `GetShardIterator`, `GetRecords`). DynamoDB
  transactions are authorized by the per-item actions (`PutItem`, `DeleteItem`,
  `ConditionCheckItem`), not a `TransactWriteItems` IAM action. This is the
  runtime role once the table and stream exist. It intentionally omits
  `CreateTable`, `UpdateTable` and `DeleteTable`; add them only to the
  provisioning role that creates the table or normalizes the stream view type.
  If your IaC enables TTL and PITR out of band, the runtime role only needs the
  `DescribeTimeToLive`, `DescribeContinuousBackups` and `ListBackups` reads.
- [`docs/staging-iam-policy.json`](staging-iam-policy.json): staging operator
  policy adding table lifecycle, backup/PITR restore, CloudWatch alarms and
  account-level listing (`ListTables`, `ListBackups`, which require resource
  `"*"`). Table resource ARNs are scoped to `dbstg*` and `dynamo_base*`; the
  script enforces `dbstg_` prefixes.

Validate policy JSON before use:

```bash
python3 -m json.tool docs/staging-iam-policy.json >/dev/null
python3 -m json.tool docs/staging-iam-runtime-policy.json >/dev/null
```

Validate a policy without credentials or resource creation using
`aws iam simulate-custom-policy` with a one-element policy JSON array:

```bash
python3 -c 'import json; print(json.dumps([open("docs/staging-iam-runtime-policy.json").read()]))' \
  > /tmp/runtime-policy-input.json
aws iam simulate-custom-policy \
  --policy-input-list file:///tmp/runtime-policy-input.json \
  --action-names dynamodb:GetItem dynamodb:PutItem dynamodb:DeleteItem \
    dynamodb:ConditionCheckItem dynamodb:Query dynamodb:Scan \
    dynamodb:BatchGetItem dynamodb:BatchWriteItem dynamodb:DescribeTable \
    dynamodb:DescribeTimeToLive dynamodb:UpdateTimeToLive \
    dynamodb:DescribeContinuousBackups dynamodb:UpdateContinuousBackups \
    dynamodb:UpdateTable dynamodb:CreateTable dynamodb:DeleteTable \
  --resource-arns arn:aws:dynamodb:us-east-1:000000000000:table/dynamo_base_stg \
  --query 'EvaluationResults[].{action:EvalActionName,decision:EvalDecision}' --output table
```

The simulator must be called separately for table actions, Streams actions
with a stream ARN, `dynamodb:ListBackups` and CloudWatch actions with
`--resource-arns '*'`; mixing services or resource types in one simulation
returns `InvalidInput`. Include
the transaction sub-actions (`DeleteItem`, `ConditionCheckItem`) so the check
would catch a policy that only names non-existent transaction action aliases.

## Alarms and metrics

The service emits CloudWatch Embedded Metric Format JSON on stdout when
`DYNAMO_BASE_METRICS_NAMESPACE` is set (namespace default in the script:
`DynamoBaseStaging`). Metrics and dimension:

| Metric             | Unit    | Dimension | Meaning                                                 |
|--------------------|---------|-----------|---------------------------------------------------------|
| `RecordsProcessed` | Count   | `Table`   | Record change events published per interval             |
| `PollErrors`       | Count   | `Table`   | Stream poll/discovery errors                            |
| `StreamLagSeconds` | Seconds | `Table`   | Max `now - ApproximateCreationDateTime` in the interval |
| `ActiveShards`     | Count   | `Table`   | Shards currently tracked                                |

EMF lines must be shipped to CloudWatch Logs (CloudWatch agent, FireLens, or a
log subscription) to become CloudWatch metrics. The staging script creates the
alarms for the namespace and verifies their definitions; local runs write the
same EMF lines to stdout. The script also creates alarms for DynamoDB
`ThrottledRequests`, `SystemErrors`, `UserErrors`,
`ConsumedReadCapacityUnits` and `ConsumedWriteCapacityUnits` on the staging
service table.

## Backup and restore recovery steps

1. Enable PITR: `aws dynamodb update-continuous-backups --table-name <table>
   --point-in-time-recovery-specification PointInTimeRecoveryEnabled=true`.
2. Create a backup or choose a PITR timestamp:
   `aws dynamodb create-backup --table-name <table> --backup-name <name>`.
3. Restore into a new table:
   `aws dynamodb restore-table-from-backup --target-table-name <restored>
   --backup-arn <arn> --billing-mode-override PAY_PER_REQUEST` (or
   `restore-table-to-point-in-time --source-table-name <table> --target-table-name
   <restored> --use-latest-restorable-time`).
4. Restored tables do **not** keep Streams settings; set
   `DYNAMO_BASE_TABLE=<restored>` and start the service (or run the
   restored-table test) so `EnsureTable` enables `NEW_AND_OLD_IMAGES`.
5. Restored tables still contain checkpoint items and the scope start marker
   from the old stream. Old shard IDs do not exist in the new stream; after
   `EnsureTable` enables Streams, checkpointed shards resume by sequence and
   unseen shards open with the persisted scope start cutoff so writes after the
   original scope start are processed without replaying pre-scope history.
   Keep unique `DYNAMO_BASE_STREAM_INSTANCE_ID` values per instance and verify
   new writes arrive before switching traffic.
6. Recreate CloudWatch alarms and IAM policies for the restored table name;
   backup/PITR do not restore alarms, tags, IAM or TTL.

## Measured staging results

Run: 2026-12-29 UTC (2026-12-30 local), account `975050036822`,
region `ap-southeast-1`, branch `feat/aws-staging-verification` (see the PR
linked from issue #8). Artifacts under `.staging/drill2211745`,
`.staging/drill3214506` (marker-verified backup drill rerun) and
`.staging/fulltests2212406`, `.staging/revfinal215056` (local only, gitignored).

| Measurement | Result |
| --- | --- |
| Full Go + official SDK suite (`go test ./... -count=1 -timeout 30m`, staging mode) | PASS in 593.44s (latest rerun; initial run 595.93s); API 587.8s, core 218.0s, realtime 78.9s, store 343.9s |
| Official PocketBase JS SDK steps | 48/48 steps passed (inside API package) |
| GSI immediate list visibility (`gsi1`, 25 concurrent writes) | 25/25 visible immediately at 0.361s; convergence 0.414s |
| GSI cascade fallback visibility (1 child) | 1/1 visible immediately at 0.237s; convergence 0.292s |
| Streams multi-instance + checkpoint scope | `stg-a` and `stg-b` both consumed event and saved independent checkpoints (`shardId-...4e1e7609`, seq `2000002484065858545146`) |
| Streams disconnect + restart | resumed instance consumed later events with no replay on the recorded checkpoint |
| Streams table shards | 4 active shards per on-demand table on real AWS |
| Stream consumer EMF metrics | 42 records, max `StreamLagSeconds` 1.436s, 4 active shards, `PollErrors` 0 |
| API workload: author create | avg 402.92ms (1 call) |
| API workload: book create x40 | avg 479.73ms, p50 474.47ms, p95 524.44ms, max 613.67ms |
| API workload: indexed filter + sort x5 | avg 408.23ms, p50 417.38ms, p95 418.25ms |
| API workload: relation join + expand x5 | avg 586.15ms, p50 577.61ms, p95 626.46ms |
| API workload: unindexed scan x3 | avg 349.84ms, p50 364.15ms, p95 368.89ms |
| API workload: pagination x4 | avg 419.18ms, p50 417.69ms, p95 465.55ms |
| CloudWatch consumed capacity (60s window) | read 726.00 units, write 473.00 units; throttles/errors 0 |
| PITR | enabled (`PointInTimeRecoveryStatus=ENABLED`) |
| On-demand backup | created 21:19:48 UTC, `AVAILABLE` at 21:19:50 UTC (~2s) |
| Restore from backup | started 21:19:50 UTC, table `ACTIVE` at 21:23:20 UTC (210s) |
| Restored-table startup/stream check | PASS in 7.90s (marker-verified rerun `drill3214506`): restored marker record visible, Streams re-enabled, new record consumed |
| CloudWatch alarms | 7 created and verified: throttles, system errors, user errors, read units, write units, stream lag, stream errors; deleted by cleanup |
| IAM policy simulation | runtime policy: data plane (`PutItem`, `DeleteItem`, `ConditionCheckItem`, reads) + Streams allowed; `CreateTable`/`UpdateTable`/`DeleteTable` implicit deny. Staging policy: table lifecycle, backup/PITR, alarms allowed |
| Cleanup | 0 leftover `dbstg_` tables, alarms or backups in `ap-southeast-1` |

Failures and deviations found during the real AWS run, fixed before the
passing run above:

- Real AWS tables expose 4 Streams shards from creation. A restarted consumer
  originally opened previously unseen shards at `LATEST`, missing records
  written while the instance was down. The consumer now persists a stream scope
  start marker and opens unseen shards (including closed historical shards)
  on restart with `TRIM_HORIZON` plus a scope-start/checkpoint cutoff; the
  cutoff tolerance defaults to 120s (`DYNAMO_BASE_STREAM_RESUME_SKEW_SECONDS`)
  and requires reasonably NTP-synced clocks. A trimmed checkpoint fallback and
  iterator trim reset reuse the checkpoint save time as the replay floor. The
  local and AWS restart tests re-ran green.
- `TestStreamARNRefreshesAfterExternalStreamChange` hit `ResourceInUseException`
  on AWS because the external stream disable transition had not finished. The
  test now waits for `TableStatus=ACTIVE` and retries the enable update; the
  production `ensureStream` path already waited for active transitions.
- An earlier `us-east-1` smoke run from the test location measured ~2.1s per
  create/filter and 2.6-3.8s stream lag due to cross-region latency; the
  `ap-southeast-1` run above is the reported baseline.
- GSI eventual consistency was not observable in the two probes (all records
  visible on the immediate read); the lag upper bound in this run was the
  request round trip (~0.24-0.36s), not a measured missing-record window.

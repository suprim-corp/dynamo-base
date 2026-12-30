#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

export AWS_REGION="${AWS_REGION:-us-east-1}"
RUN_ID="${STAGING_ID:-$(date -u +%Y%m%d%H%M%S)}"
PREFIX="${STAGING_PREFIX:-dbstg_${RUN_ID}}"
if [[ ! "$PREFIX" =~ ^dbstg_[a-z0-9_]+$ ]]; then
  echo "STAGING_PREFIX must match dbstg_[a-z0-9_]+ (got: $PREFIX)" >&2
  exit 2
fi

OUT_DIR="${STAGING_OUT_DIR:-$ROOT_DIR/.staging/$RUN_ID}"
mkdir -p "$OUT_DIR"
exec > >(tee "$OUT_DIR/staging.log") 2>&1

SERVICE_TABLE="${PREFIX}_service"
RESTORED_TABLE="${PREFIX}_restored"
BACKUP_NAME="${PREFIX}-backup"
PORT="${STAGING_PORT:-18090}"
EMAIL="stg-admin-${RUN_ID}@example.com"
PASSWORD="stg-admin-password-1"
METRICS_NAMESPACE="${DYNAMO_BASE_METRICS_NAMESPACE:-DynamoBaseStaging}"
RUN_TESTS="${RUN_TESTS:-1}"
RUN_SERVICE="${RUN_SERVICE:-1}"
RUN_BACKUP_DRILL="${RUN_BACKUP_DRILL:-1}"
RUN_ALARMS="${RUN_ALARMS:-1}"
RESTORE_MODE="${RESTORE_MODE:-backup}"
CLOUDWATCH_WAIT_SECONDS="${CLOUDWATCH_WAIT_SECONDS:-90}"
BACKUP_TIMEOUT_SECONDS="${BACKUP_TIMEOUT_SECONDS:-1800}"
KEEP_RESOURCES="${STAGING_KEEP_RESOURCES:-0}"

SERVICE_PID=""
BACKUP_ARN=""
ALARM_NAMES=""
WORKLOAD_END=""

# shellcheck source=scripts/staging-lib.sh
source "$ROOT_DIR/scripts/staging-lib.sh"
trap cleanup EXIT

run_service_workload() {
  log "building service binary"
  go build -o "$OUT_DIR/dynamo-base" .
  log "starting service on table $SERVICE_TABLE"
  env -u DYNAMO_BASE_ENDPOINT \
    AWS_REGION="$AWS_REGION" \
    DYNAMO_BASE_TABLE="$SERVICE_TABLE" \
    DYNAMO_BASE_METRICS_NAMESPACE="$METRICS_NAMESPACE" \
    DYNAMO_BASE_STREAM_INSTANCE_ID="staging-${RUN_ID}" \
    "$OUT_DIR/dynamo-base" serve --http "127.0.0.1:${PORT}" > "$OUT_DIR/service.log" 2>&1 &
  SERVICE_PID=$!
  wait_health

  env -u DYNAMO_BASE_ENDPOINT AWS_REGION="$AWS_REGION" DYNAMO_BASE_TABLE="$SERVICE_TABLE" \
    "$OUT_DIR/dynamo-base" superuser upsert "$EMAIL" "$PASSWORD" >/dev/null

  if [[ "$RUN_ALARMS" == "1" ]]; then
    log "creating CloudWatch alarms for $SERVICE_TABLE"
    put_alarm "${PREFIX}_throttles" AWS/DynamoDB ThrottledRequests TableName "$SERVICE_TABLE" Sum 0
    put_alarm "${PREFIX}_system_errors" AWS/DynamoDB SystemErrors TableName "$SERVICE_TABLE" Sum 0
    put_alarm "${PREFIX}_user_errors" AWS/DynamoDB UserErrors TableName "$SERVICE_TABLE" Sum 5
    put_alarm "${PREFIX}_read_units" AWS/DynamoDB ConsumedReadCapacityUnits TableName "$SERVICE_TABLE" Sum 100000
    put_alarm "${PREFIX}_write_units" AWS/DynamoDB ConsumedWriteCapacityUnits TableName "$SERVICE_TABLE" Sum 100000
    put_alarm "${PREFIX}_stream_lag" "$METRICS_NAMESPACE" StreamLagSeconds Table "$SERVICE_TABLE" Maximum 30
    put_alarm "${PREFIX}_stream_errors" "$METRICS_NAMESPACE" PollErrors Table "$SERVICE_TABLE" Sum 5
    # shellcheck disable=SC2086
    awsq cloudwatch describe-alarms --alarm-names $ALARM_NAMES --query 'MetricAlarms[].AlarmName' --output text
  fi

  WORKLOAD_START="$(python3 -c 'import datetime; print(datetime.datetime.now(datetime.UTC).strftime("%Y-%m-%dT%H:%M:%SZ"))')"
  log "running API workload"
  python3 scripts/staging_workload.py "http://127.0.0.1:${PORT}" "$EMAIL" "$PASSWORD" "$OUT_DIR/measurements.json" "$RUN_ID" | tee "$OUT_DIR/workload.txt"

  if [[ "$RUN_ALARMS" == "1" || "$RUN_BACKUP_DRILL" == "1" ]]; then
    log "waiting ${CLOUDWATCH_WAIT_SECONDS}s for CloudWatch metrics and stream checkpoints"
    sleep "$CLOUDWATCH_WAIT_SECONDS"
    WORKLOAD_END="$(python3 -c 'import datetime; print(datetime.datetime.now(datetime.UTC).strftime("%Y-%m-%dT%H:%M:%SZ"))')"
    {
      echo "window: $WORKLOAD_START .. $WORKLOAD_END"
      echo "ConsumedReadCapacityUnits: $(metric_sum AWS/DynamoDB ConsumedReadCapacityUnits TableName "$SERVICE_TABLE" "$WORKLOAD_START" "$WORKLOAD_END")"
      echo "ConsumedWriteCapacityUnits: $(metric_sum AWS/DynamoDB ConsumedWriteCapacityUnits TableName "$SERVICE_TABLE" "$WORKLOAD_START" "$WORKLOAD_END")"
      echo "ThrottledRequests: $(metric_sum AWS/DynamoDB ThrottledRequests TableName "$SERVICE_TABLE" "$WORKLOAD_START" "$WORKLOAD_END")"
      echo "UserErrors: $(metric_sum AWS/DynamoDB UserErrors TableName "$SERVICE_TABLE" "$WORKLOAD_START" "$WORKLOAD_END")"
      echo "SystemErrors: $(metric_sum AWS/DynamoDB SystemErrors TableName "$SERVICE_TABLE" "$WORKLOAD_START" "$WORKLOAD_END")"
    } | tee "$OUT_DIR/cloudwatch.txt"
  fi
}

run_backup_drill() {
  log "enabling PITR on $SERVICE_TABLE"
  awsq dynamodb update-continuous-backups \
    --table-name "$SERVICE_TABLE" \
    --point-in-time-recovery-specification PointInTimeRecoveryEnabled=true >/dev/null
  local pitr_status=""
  for _ in $(seq 1 60); do
    pitr_status="$(awsq dynamodb describe-continuous-backups --table-name "$SERVICE_TABLE" \
      --query 'ContinuousBackupsDescription.PointInTimeRecoveryDescription.PointInTimeRecoveryStatus' --output text 2>/dev/null || true)"
    [[ "$pitr_status" == "ENABLED" ]] && break
    sleep 2
  done
  echo "PITR status: $pitr_status" | tee "$OUT_DIR/backup.txt"
  if [[ "$pitr_status" != "ENABLED" ]]; then
    log "PITR did not become ENABLED on $SERVICE_TABLE"
    return 1
  fi

  if [[ "$RESTORE_MODE" == "pitr" ]]; then
    local target_epoch
    target_epoch="$(python3 - "$WORKLOAD_END" <<'PYINNER'
import datetime, sys
raw = sys.argv[1]
if not raw:
    print(int(datetime.datetime.now(datetime.UTC).timestamp()))
else:
    print(int(datetime.datetime.strptime(raw, "%Y-%m-%dT%H:%M:%SZ").replace(tzinfo=datetime.UTC).timestamp()))
PYINNER
)"
    log "waiting for PITR latest restorable time to cover workload end"
    local pitr_deadline=$((SECONDS + BACKUP_TIMEOUT_SECONDS)) latest
    local pitr_covered=0
    while (( SECONDS < pitr_deadline )); do
      latest="$(awsq dynamodb describe-continuous-backups --table-name "$SERVICE_TABLE" \
        --query 'ContinuousBackupsDescription.PointInTimeRecoveryDescription.LatestRestorableDateTime' --output text 2>/dev/null || true)"
      if [[ -n "$latest" && "$latest" != "None" ]]; then
        local latest_epoch
        latest_epoch="$(python3 - "$latest" <<'PYINNER2'
import datetime, sys
raw = sys.argv[1].replace("Z", "+00:00")
print(int(datetime.datetime.fromisoformat(raw).timestamp()))
PYINNER2
)"
        if (( latest_epoch >= target_epoch )); then
          pitr_covered=1
          break
        fi
      fi
      sleep 10
    done
    if (( pitr_covered != 1 )); then
      log "PITR latest restorable time did not cover workload end within ${BACKUP_TIMEOUT_SECONDS}s"
      return 1
    fi
    log "restoring $SERVICE_TABLE via PITR to $RESTORED_TABLE"
    awsq dynamodb restore-table-to-point-in-time \
      --source-table-name "$SERVICE_TABLE" \
      --target-table-name "$RESTORED_TABLE" \
      --use-latest-restorable-time >/dev/null
  else
    log "creating on-demand backup $BACKUP_NAME"
    BACKUP_ARN="$(awsq dynamodb create-backup --table-name "$SERVICE_TABLE" --backup-name "$BACKUP_NAME" --query 'BackupDetails.BackupArn' --output text)"
    echo "backup arn: $BACKUP_ARN" | tee -a "$OUT_DIR/backup.txt"
    local deadline=$((SECONDS + BACKUP_TIMEOUT_SECONDS)) status
    while (( SECONDS < deadline )); do
      status="$(awsq dynamodb describe-backup --backup-arn "$BACKUP_ARN" --query 'BackupDescription.BackupDetails.BackupStatus' --output text 2>/dev/null || true)"
      if [[ "$status" == "AVAILABLE" ]]; then
        break
      fi
      sleep 10
    done
    if [[ "${status:-}" != "AVAILABLE" ]]; then
      log "backup did not become AVAILABLE within ${BACKUP_TIMEOUT_SECONDS}s"
      return 1
    fi
    log "backup available; restoring to $RESTORED_TABLE"
    awsq dynamodb restore-table-from-backup \
      --target-table-name "$RESTORED_TABLE" \
      --backup-arn "$BACKUP_ARN" \
      --billing-mode-override PAY_PER_REQUEST >/dev/null
  fi

  wait_table_active "$RESTORED_TABLE" "$BACKUP_TIMEOUT_SECONDS"
  log "restored table active; verifying startup, data and stream consumption"
  env -u DYNAMO_BASE_ENDPOINT \
    DYNAMO_BASE_AWS_STAGING=1 \
    DYNAMO_BASE_WAIT_TIMEOUT_SECONDS="${DYNAMO_BASE_WAIT_TIMEOUT_SECONDS:-300}" \
    DYNAMO_BASE_RESTORED_TABLE="$RESTORED_TABLE" \
    DYNAMO_BASE_RESTORED_COLLECTION="stg_books_${RUN_ID}" \
    DYNAMO_BASE_RESTORED_RECORD_ID="stgrestore00001" \
    go test ./internal/realtime -run TestStagingRestoredTableEnablesStreamAndConsumes -count=1 -v 2>&1 | tee "$OUT_DIR/restore-test.log"
}

check_tools
log "staging run $RUN_ID in $AWS_REGION with table prefix $PREFIX"
aws sts get-caller-identity --query 'Arn' --output text | tee "$OUT_DIR/identity.txt"

if [[ "$RUN_TESTS" == "1" ]]; then
  run_go_tests
fi
if [[ "$RUN_SERVICE" == "1" ]]; then
  run_service_workload
fi
if [[ "$RUN_BACKUP_DRILL" == "1" ]]; then
  run_backup_drill
fi
log "staging run finished; artifacts in $OUT_DIR"

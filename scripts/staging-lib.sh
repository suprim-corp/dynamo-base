#!/usr/bin/env bash
# Helper functions sourced by scripts/aws-staging.sh.

log() { printf '\n[%s] %s\n' "$(date -u +%H:%M:%S)" "$*"; }
awsq() { aws --region "$AWS_REGION" "$@"; }

cleanup() {
  if [[ -n "$SERVICE_PID" ]] && kill -0 "$SERVICE_PID" 2>/dev/null; then
    kill "$SERVICE_PID" 2>/dev/null || true
    wait "$SERVICE_PID" 2>/dev/null || true
  fi
  if [[ "$KEEP_RESOURCES" == "1" ]]; then
    log "STAGING_KEEP_RESOURCES=1: leaving staging resources in place"
    return
  fi
  if [[ -n "$BACKUP_ARN" ]]; then
    awsq dynamodb delete-backup --backup-arn "$BACKUP_ARN" >/dev/null 2>&1 || true
  fi
  if [[ -n "$ALARM_NAMES" ]]; then
    # shellcheck disable=SC2086
    awsq cloudwatch delete-alarms --alarm-names $ALARM_NAMES >/dev/null 2>&1 || true
  fi
  awsq dynamodb delete-table --table-name "$RESTORED_TABLE" >/dev/null 2>&1 || true
  awsq dynamodb delete-table --table-name "$SERVICE_TABLE" >/dev/null 2>&1 || true
  local tables
  tables="$(awsq dynamodb list-tables --query 'TableNames' --output text 2>/dev/null || true)"
  for table in $tables; do
    if [[ "$table" == "$PREFIX"* ]]; then
      awsq dynamodb delete-table --table-name "$table" >/dev/null 2>&1 || true
    fi
  done
}

check_tools() {
  for binary in aws go python3 curl; do
    command -v "$binary" >/dev/null || { echo "missing required tool: $binary" >&2; exit 2; }
  done
}

wait_table_active() {
  local table="$1"
  local timeout="$2"
  local deadline=$((SECONDS + timeout))
  local status
  while (( SECONDS < deadline )); do
    status="$(awsq dynamodb describe-table --table-name "$table" --query 'Table.TableStatus' --output text 2>/dev/null || true)"
    if [[ "$status" == "ACTIVE" ]]; then
      return 0
    fi
    sleep 5
  done
  log "table $table did not become ACTIVE within ${timeout}s"
  return 1
}

wait_health() {
  local deadline=$((SECONDS + 300))
  while (( SECONDS < deadline )); do
    if curl -fsS "http://127.0.0.1:${PORT}/api/health" >/dev/null 2>&1; then
      return 0
    fi
    if ! kill -0 "$SERVICE_PID" 2>/dev/null; then
      log "service exited before health check; log:"
      tail -n 30 "$OUT_DIR/service.log" || true
      return 1
    fi
    sleep 2
  done
  log "service did not become healthy within 300s"
  return 1
}

put_alarm() {
  local name="$1" namespace="$2" metric="$3" dim_name="$4" dim_value="$5" statistic="$6" threshold="$7"
  awsq cloudwatch put-metric-alarm \
    --alarm-name "$name" \
    --alarm-description "dynamo-base staging run $RUN_ID" \
    --namespace "$namespace" \
    --metric-name "$metric" \
    --dimensions "Name=${dim_name},Value=${dim_value}" \
    --statistic "$statistic" \
    --period 60 \
    --evaluation-periods 1 \
    --threshold "$threshold" \
    --comparison-operator GreaterThanThreshold \
    --treat-missing-data notBreaching \
    --no-cli-pager >/dev/null
  ALARM_NAMES="${ALARM_NAMES} ${name}"
}

metric_sum() {
  local namespace="$1" metric="$2" dim_name="$3" dim_value="$4" start="$5" end="$6"
  awsq cloudwatch get-metric-statistics \
    --namespace "$namespace" \
    --metric-name "$metric" \
    --dimensions "Name=${dim_name},Value=${dim_value}" \
    --start-time "$start" \
    --end-time "$end" \
    --period 60 \
    --statistics Sum \
    --query 'Datapoints[].Sum' --output text 2>/dev/null | awk '{for (i=1;i<=NF;i++) s+=$i} END {if (s=="") s=0; printf "%.2f\n", s+0}'
}

run_go_tests() {
  log "running full Go and official PocketBase SDK suite against real AWS staging"
  env -u DYNAMO_BASE_ENDPOINT \
    DYNAMO_BASE_AWS_STAGING=1 \
    DYNAMO_BASE_TEST_TABLE_PREFIX="$PREFIX" \
    DYNAMO_BASE_WAIT_TIMEOUT_SECONDS="${DYNAMO_BASE_WAIT_TIMEOUT_SECONDS:-300}" \
    DYNAMO_BASE_METRICS_NAMESPACE="$METRICS_NAMESPACE" \
    go test ./... -count=1 -timeout 30m 2>&1 | tee "$OUT_DIR/go-test.log"
}

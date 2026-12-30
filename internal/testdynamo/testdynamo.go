// Package testdynamo provides shared configuration for DynamoDB-backed tests.
// Tests run against DynamoDB Local when DYNAMO_BASE_ENDPOINT is set, or against
// real AWS when DYNAMO_BASE_AWS_STAGING=1 (credentials come from the AWS SDK
// default chain, or from DYNAMO_BASE_ENDPOINT if both are set).
package testdynamo

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/suprim-corp/dynamo-base/internal/store"
)

const StagingEnv = "DYNAMO_BASE_AWS_STAGING"

// Enabled reports whether integration tests should run. Staging mode is
// explicit so a developer with ambient AWS credentials does not accidentally
// run tests against a real account.
func Enabled() bool {
	return os.Getenv("DYNAMO_BASE_ENDPOINT") != "" || os.Getenv(StagingEnv) == "1"
}

// Require skips the test when neither local endpoint nor staging mode is set.
func Require(t testing.TB) {
	t.Helper()
	if !Enabled() {
		t.Skip("set DYNAMO_BASE_ENDPOINT for DynamoDB Local or DYNAMO_BASE_AWS_STAGING=1 for AWS staging")
	}
}

// StagingOnly skips unless tests target real AWS staging (staging flag set and
// no local endpoint), so AWS-only probes do not run in the local suite.
func StagingOnly(t testing.TB) {
	t.Helper()
	if os.Getenv(StagingEnv) != "1" || os.Getenv("DYNAMO_BASE_ENDPOINT") != "" {
		t.Skip("set DYNAMO_BASE_AWS_STAGING=1 without DYNAMO_BASE_ENDPOINT for real AWS staging")
	}
}

// Config returns the DynamoDB config derived from the environment without a
// table name assigned.
func Config(t testing.TB) store.DynamoConfig {
	t.Helper()
	Require(t)
	cfg, err := store.ConfigFromEnv("")
	if err != nil {
		t.Fatalf("load test DynamoDB config: %v", err)
	}
	return cfg
}

// TableName returns a unique table name under the given prefix. Setting
// DYNAMO_BASE_TEST_TABLE_PREFIX scopes all test tables under one staging run
// prefix so a sweep can remove leftovers.
func TableName(prefix string) string {
	if runPrefix := os.Getenv("DYNAMO_BASE_TEST_TABLE_PREFIX"); runPrefix != "" {
		prefix = runPrefix + "_" + prefix
	}
	suffix := make([]byte, 6)
	if _, err := rand.Read(suffix); err != nil {
		return prefix + "_" + time.Now().UTC().Format("150405.000000000")
	}
	return prefix + "_" + hex.EncodeToString(suffix)
}

// New creates a unique table-backed store for a test and deletes the table on
// cleanup, keeping real AWS staging runs free of leftover tables.
func New(t testing.TB, prefix string) *store.Dynamo {
	t.Helper()
	Require(t)
	cfg := Config(t)
	cfg.Table = TableName(prefix)
	d, err := store.NewDynamo(context.Background(), cfg)
	if err != nil {
		t.Fatalf("NewDynamo(%s): %v", cfg.Table, err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		deadline := time.Now().Add(3 * time.Minute)
		for {
			err := d.DeleteTable(ctx)
			if err == nil {
				return
			}
			if !errors.As(err, new(*types.ResourceInUseException)) || time.Now().After(deadline) {
				t.Logf("cleanup table %s: %v", cfg.Table, err)
				return
			}
			time.Sleep(2 * time.Second)
		}
	})
	return d
}

// RawClient builds a DynamoDB client using the same endpoint/credential rules
// as store.NewDynamo for tests that must manipulate tables directly.
func RawClient(t testing.TB) *dynamodb.Client {
	t.Helper()
	Require(t)
	cfg := Config(t)
	region := cfg.Region
	if region == "" {
		region = "us-east-1"
	}
	opts := []func(*awsconfig.LoadOptions) error{awsconfig.WithRegion(region)}
	accessKey := cfg.AccessKeyID
	secretKey := cfg.SecretAccessKey
	if accessKey == "" && cfg.Endpoint != "" && os.Getenv("AWS_ACCESS_KEY_ID") == "" {
		accessKey, secretKey = "local", "local"
	}
	if accessKey != "" {
		opts = append(opts, awsconfig.WithCredentialsProvider(
			credentials.NewStaticCredentialsProvider(accessKey, secretKey, ""),
		))
	}
	awsCfg, err := awsconfig.LoadDefaultConfig(context.Background(), opts...)
	if err != nil {
		t.Fatalf("load AWS config: %v", err)
	}
	return dynamodb.NewFromConfig(awsCfg, func(o *dynamodb.Options) {
		if cfg.Endpoint != "" {
			o.BaseEndpoint = aws.String(cfg.Endpoint)
		}
	})
}

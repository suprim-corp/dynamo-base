package store_test

import (
	"context"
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

func rawDynamoClient(t *testing.T) *dynamodb.Client {
	t.Helper()
	endpoint := os.Getenv("DYNAMO_BASE_ENDPOINT")
	if endpoint == "" {
		t.Skip("DYNAMO_BASE_ENDPOINT not set; skipping DynamoDB stream test")
	}
	cfg, err := awsconfig.LoadDefaultConfig(context.Background(),
		awsconfig.WithRegion("us-east-1"),
		awsconfig.WithCredentialsProvider(credentials.NewStaticCredentialsProvider("local", "local", "")))
	if err != nil {
		t.Fatalf("load AWS config: %v", err)
	}
	return dynamodb.NewFromConfig(cfg, func(o *dynamodb.Options) {
		o.BaseEndpoint = aws.String(endpoint)
	})
}

func waitTableActive(t *testing.T, client *dynamodb.Client, table string) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		out, err := client.DescribeTable(context.Background(), &dynamodb.DescribeTableInput{
			TableName: aws.String(table),
		})
		if err == nil && out.Table != nil && out.Table.TableStatus == types.TableStatusActive {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("table %s not active: %v", table, err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestNewDynamoFixesExistingStreamViewType(t *testing.T) {
	client := rawDynamoClient(t)
	ctx := context.Background()
	table := "dynamo_base_stream_view_" + randomSuffix()
	_, err := client.CreateTable(ctx, &dynamodb.CreateTableInput{
		TableName: aws.String(table),
		AttributeDefinitions: []types.AttributeDefinition{
			{AttributeName: aws.String("pk"), AttributeType: types.ScalarAttributeTypeS},
			{AttributeName: aws.String("sk"), AttributeType: types.ScalarAttributeTypeS},
		},
		KeySchema: []types.KeySchemaElement{
			{AttributeName: aws.String("pk"), KeyType: types.KeyTypeHash},
			{AttributeName: aws.String("sk"), KeyType: types.KeyTypeRange},
		},
		BillingMode: types.BillingModePayPerRequest,
		StreamSpecification: &types.StreamSpecification{
			StreamEnabled:  aws.Bool(true),
			StreamViewType: types.StreamViewTypeKeysOnly,
		},
	})
	if err != nil {
		t.Fatalf("CreateTable: %v", err)
	}
	t.Cleanup(func() {
		_, _ = client.DeleteTable(ctx, &dynamodb.DeleteTableInput{TableName: aws.String(table)})
	})
	waitTableActive(t, client, table)

	d, err := store.NewDynamo(ctx, store.DynamoConfig{
		Table:    table,
		Region:   "us-east-1",
		Endpoint: os.Getenv("DYNAMO_BASE_ENDPOINT"),
	})
	if err != nil {
		t.Fatalf("NewDynamo with existing KEYS_ONLY stream: %v", err)
	}
	out, err := client.DescribeTable(ctx, &dynamodb.DescribeTableInput{TableName: aws.String(table)})
	if err != nil {
		t.Fatalf("DescribeTable: %v", err)
	}
	spec := out.Table.StreamSpecification
	if spec == nil || !aws.ToBool(spec.StreamEnabled) ||
		spec.StreamViewType != types.StreamViewTypeNewAndOldImages {
		t.Fatalf("stream spec = %+v, want enabled NEW_AND_OLD_IMAGES", spec)
	}
	arn, err := d.StreamARN(ctx)
	if err != nil || arn == "" {
		t.Fatalf("StreamARN after normalization = %q, %v", arn, err)
	}
}

func TestStreamARNRefreshesAfterExternalStreamChange(t *testing.T) {
	client := rawDynamoClient(t)
	ctx := context.Background()
	table := "dynamo_base_stream_arn_" + randomSuffix()
	d, err := store.NewDynamo(ctx, store.DynamoConfig{
		Table:    table,
		Region:   "us-east-1",
		Endpoint: os.Getenv("DYNAMO_BASE_ENDPOINT"),
	})
	if err != nil {
		t.Fatalf("NewDynamo: %v", err)
	}
	t.Cleanup(func() {
		_, _ = client.DeleteTable(ctx, &dynamodb.DeleteTableInput{TableName: aws.String(table)})
	})
	arn1, err := d.StreamARN(ctx)
	if err != nil || arn1 == "" {
		t.Fatalf("initial StreamARN = %q, %v", arn1, err)
	}

	if _, err := client.UpdateTable(ctx, &dynamodb.UpdateTableInput{
		TableName: aws.String(table),
		StreamSpecification: &types.StreamSpecification{
			StreamEnabled: aws.Bool(false),
		},
	}); err != nil {
		t.Fatalf("disable stream: %v", err)
	}
	waitForStream(t, client, table, false)
	if arn, err := d.StreamARN(ctx); err == nil {
		t.Fatalf("StreamARN after external disable = %q, want error", arn)
	}

	if _, err := client.UpdateTable(ctx, &dynamodb.UpdateTableInput{
		TableName: aws.String(table),
		StreamSpecification: &types.StreamSpecification{
			StreamEnabled:  aws.Bool(true),
			StreamViewType: types.StreamViewTypeNewAndOldImages,
		},
	}); err != nil {
		t.Fatalf("enable stream: %v", err)
	}
	waitForStream(t, client, table, true)
	arn2, err := d.StreamARN(ctx)
	if err != nil || arn2 == "" {
		t.Fatalf("StreamARN after external re-enable = %q, %v", arn2, err)
	}
}

func waitForStream(t *testing.T, client *dynamodb.Client, table string, enabled bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		out, err := client.DescribeTable(context.Background(), &dynamodb.DescribeTableInput{
			TableName: aws.String(table),
		})
		if err == nil && out.Table != nil {
			spec := out.Table.StreamSpecification
			actual := spec != nil && aws.ToBool(spec.StreamEnabled)
			ready := actual == enabled
			if enabled && ready {
				ready = aws.ToString(out.Table.LatestStreamArn) != ""
			}
			if ready {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("stream enabled=%v for %s not reached: %v", enabled, table, err)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

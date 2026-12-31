package store

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/aws/aws-sdk-go-v2/service/dynamodbstreams"
)

const (
	tableGSIName       = "gsi1"
	metaSK             = "meta"
	recordSK           = "data"
	defaultWaitTimeout = 5 * time.Minute
)

// DynamoConfig configures the DynamoDB store. Empty fields fall back to the
// default AWS SDK config chain (env vars, shared config, IAM role).
type DynamoConfig struct {
	Table           string
	Region          string
	Endpoint        string
	AccessKeyID     string
	SecretAccessKey string
	// WaitTimeout limits table creation and stream transition polling. Zero
	// uses defaultWaitTimeout (5 minutes) so real AWS UpdateTable transitions
	// have room to complete.
	WaitTimeout time.Duration
}

// ConfigFromEnv builds a DynamoConfig from DYNAMO_BASE_* and AWS_* variables.
// Explicit argument fields override the environment where set.
func ConfigFromEnv(table string) (DynamoConfig, error) {
	if table == "" {
		table = os.Getenv("DYNAMO_BASE_TABLE")
	}
	if table == "" {
		table = "dynamo_base"
	}
	region := os.Getenv("AWS_REGION")
	if region == "" {
		region = os.Getenv("AWS_DEFAULT_REGION")
	}
	if region == "" {
		region = "us-east-1"
	}
	endpoint := os.Getenv("DYNAMO_BASE_ENDPOINT")
	if endpoint == "" {
		endpoint = os.Getenv("DYNAMO_ENDPOINT")
	}
	var wait time.Duration
	if raw := os.Getenv("DYNAMO_BASE_WAIT_TIMEOUT_SECONDS"); raw != "" {
		seconds, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || seconds <= 0 {
			return DynamoConfig{}, fmt.Errorf("invalid DYNAMO_BASE_WAIT_TIMEOUT_SECONDS %q: must be a positive integer", raw)
		}
		wait = time.Duration(seconds) * time.Second
	}
	return DynamoConfig{
		Table:           table,
		Region:          region,
		Endpoint:        endpoint,
		AccessKeyID:     os.Getenv("AWS_ACCESS_KEY_ID"),
		SecretAccessKey: os.Getenv("AWS_SECRET_ACCESS_KEY"),
		WaitTimeout:     wait,
	}, nil
}

// Dynamo is a Store backed by a single DynamoDB table.
//
// Table layout (keys: pk HASH, sk RANGE; GSI gsi1 on gsi1pk/gsi1sk):
//
//	collection#<id>          meta  -> data: collection object
//	collection_name#<name>   meta  -> id: collection id
//	record#<cid>#<rid>       data  -> data: record object
//	                                   gsi1pk: records#<cid>
//	                                   gsi1sk: <created>#<rid>
//	idxeq#<cid>#<gen>#<field>#<hex(value)>  <created>#<rid> -> rid: <rid>
//	idxsort#<cid>#<gen>#<field>    <encoded>\0\0<created>\0<rid> -> rid: <rid>
//	idxsortd#<cid>#<gen>#<field>   <encoded>\0\0<inverted created\0<rid>> -> rid: <rid>
//
// Index items carry no GSI attributes; cleanup scans the base table by pk.
type Dynamo struct {
	table        string
	client       *dynamodb.Client
	streamClient *dynamodbstreams.Client
	waitTimeout  time.Duration
}

// NewDynamo constructs the client and ensures the backing table exists.
func NewDynamo(ctx context.Context, cfg DynamoConfig) (*Dynamo, error) {
	if cfg.Table == "" {
		cfg.Table = "dynamo_base"
	}
	region := cfg.Region
	if region == "" {
		region = "us-east-1"
	}

	opts := []func(*awsconfig.LoadOptions) error{awsconfig.WithRegion(region)}

	accessKey := cfg.AccessKeyID
	secretKey := cfg.SecretAccessKey
	if accessKey == "" && cfg.Endpoint != "" && os.Getenv("AWS_ACCESS_KEY_ID") == "" {
		// DynamoDB Local accepts any credentials; avoid the IMDS probe.
		accessKey, secretKey = "local", "local"
	}
	if accessKey != "" {
		opts = append(opts, awsconfig.WithCredentialsProvider(
			credentials.NewStaticCredentialsProvider(accessKey, secretKey, ""),
		))
	}

	awsCfg, err := awsconfig.LoadDefaultConfig(ctx, opts...)
	if err != nil {
		return nil, fmt.Errorf("load AWS config: %w", err)
	}

	client := dynamodb.NewFromConfig(awsCfg, func(o *dynamodb.Options) {
		if cfg.Endpoint != "" {
			o.BaseEndpoint = aws.String(cfg.Endpoint)
		}
	})
	streamClient := dynamodbstreams.NewFromConfig(awsCfg, func(o *dynamodbstreams.Options) {
		if cfg.Endpoint != "" {
			o.BaseEndpoint = aws.String(cfg.Endpoint)
		}
	})

	waitTimeout := cfg.WaitTimeout
	if waitTimeout <= 0 {
		waitTimeout = defaultWaitTimeout
	}
	d := &Dynamo{table: cfg.Table, client: client, streamClient: streamClient, waitTimeout: waitTimeout}
	if err := d.EnsureTable(ctx); err != nil {
		return nil, err
	}
	return d, nil
}

// TableName returns the backing DynamoDB table name.
func (d *Dynamo) TableName() string { return d.table }

// DeleteTable removes the backing table. It is intended for staging and test
// cleanup; a missing table is treated as success.
func (d *Dynamo) DeleteTable(ctx context.Context) error {
	_, err := d.client.DeleteTable(ctx, &dynamodb.DeleteTableInput{
		TableName: aws.String(d.table),
	})
	var notFound *types.ResourceNotFoundException
	if err != nil && !errors.As(err, &notFound) {
		return fmt.Errorf("delete table %q: %w", d.table, err)
	}
	return nil
}

// EnsureTable creates the backing table (on-demand, with gsi1) if missing.
func (d *Dynamo) EnsureTable(ctx context.Context) error {
	_, err := d.client.DescribeTable(ctx, &dynamodb.DescribeTableInput{
		TableName: aws.String(d.table),
	})
	if err == nil {
		return d.ensureTableCapabilities(ctx)
	}
	var notFound *types.ResourceNotFoundException
	if !errors.As(err, &notFound) {
		return fmt.Errorf("describe table %q: %w", d.table, err)
	}

	attrDefs := []types.AttributeDefinition{
		{AttributeName: aws.String("pk"), AttributeType: types.ScalarAttributeTypeS},
		{AttributeName: aws.String("sk"), AttributeType: types.ScalarAttributeTypeS},
		{AttributeName: aws.String("gsi1pk"), AttributeType: types.ScalarAttributeTypeS},
		{AttributeName: aws.String("gsi1sk"), AttributeType: types.ScalarAttributeTypeS},
	}
	keySchema := []types.KeySchemaElement{
		{AttributeName: aws.String("pk"), KeyType: types.KeyTypeHash},
		{AttributeName: aws.String("sk"), KeyType: types.KeyTypeRange},
	}
	gsis := []types.GlobalSecondaryIndex{
		{
			IndexName: aws.String(tableGSIName),
			KeySchema: []types.KeySchemaElement{
				{AttributeName: aws.String("gsi1pk"), KeyType: types.KeyTypeHash},
				{AttributeName: aws.String("gsi1sk"), KeyType: types.KeyTypeRange},
			},
			Projection: &types.Projection{ProjectionType: types.ProjectionTypeAll},
		},
	}

	_, err = d.client.CreateTable(ctx, &dynamodb.CreateTableInput{
		TableName:              aws.String(d.table),
		AttributeDefinitions:   attrDefs,
		KeySchema:              keySchema,
		GlobalSecondaryIndexes: gsis,
		BillingMode:            types.BillingModePayPerRequest,
		StreamSpecification: &types.StreamSpecification{
			StreamEnabled:  aws.Bool(true),
			StreamViewType: types.StreamViewTypeNewAndOldImages,
		},
	})
	if err != nil {
		var inUse *types.ResourceInUseException
		if !errors.As(err, &inUse) {
			return fmt.Errorf("create table %q: %w", d.table, err)
		}
	}

	deadline := time.Now().Add(d.waitTimeout)
	for {
		out, derr := d.client.DescribeTable(ctx, &dynamodb.DescribeTableInput{
			TableName: aws.String(d.table),
		})
		if derr == nil && out.Table != nil && out.Table.TableStatus == types.TableStatusActive {
			return d.ensureTableCapabilities(ctx)
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("table %q did not become active in time", d.table)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}

func (d *Dynamo) ensureTableCapabilities(ctx context.Context) error {
	if err := d.ensureStream(ctx); err != nil {
		return err
	}
	if err := d.ensureTTL(ctx); err != nil {
		return err
	}
	return d.ensurePITR(ctx)
}

func collectionPK(id string) string       { return "collection#" + id }
func collectionNamePK(name string) string { return "collection_name#" + name }
func recordPK(cid, rid string) string     { return "record#" + cid + "#" + rid }
func recordsGSIPK(cid string) string      { return "records#" + cid }

func sAttr(v string) types.AttributeValue {
	return &types.AttributeValueMemberS{Value: v}
}

func decodeData(item map[string]types.AttributeValue, key string) (map[string]any, error) {
	av, ok := item[key]
	if !ok {
		return nil, fmt.Errorf("item is missing %q attribute", key)
	}
	v, err := fromAttr(av)
	if err != nil {
		return nil, err
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("attribute %q is not a map", key)
	}
	return m, nil
}

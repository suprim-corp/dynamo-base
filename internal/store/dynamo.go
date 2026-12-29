package store

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/aws/aws-sdk-go-v2/service/dynamodbstreams"
)

const (
	tableGSIName = "gsi1"
	metaSK       = "meta"
	recordSK     = "data"
)

// DynamoConfig configures the DynamoDB store. Empty fields fall back to the
// default AWS SDK config chain (env vars, shared config, IAM role).
type DynamoConfig struct {
	Table           string
	Region          string
	Endpoint        string
	AccessKeyID     string
	SecretAccessKey string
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
	streamARN    string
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

	d := &Dynamo{table: cfg.Table, client: client, streamClient: streamClient}
	if err := d.EnsureTable(ctx); err != nil {
		return nil, err
	}
	return d, nil
}

// EnsureTable creates the backing table (on-demand, with gsi1) if missing.
func (d *Dynamo) EnsureTable(ctx context.Context) error {
	_, err := d.client.DescribeTable(ctx, &dynamodb.DescribeTableInput{
		TableName: aws.String(d.table),
	})
	if err == nil {
		return d.ensureStream(ctx)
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

	deadline := time.Now().Add(60 * time.Second)
	for {
		out, derr := d.client.DescribeTable(ctx, &dynamodb.DescribeTableInput{
			TableName: aws.String(d.table),
		})
		if derr == nil && out.Table != nil && out.Table.TableStatus == types.TableStatusActive {
			return d.ensureStream(ctx)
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

// ensureStream enables DynamoDB Streams with NEW_AND_OLD_IMAGES when needed
// and records the latest stream ARN for the consumer.
func (d *Dynamo) ensureStream(ctx context.Context) error {
	out, err := d.client.DescribeTable(ctx, &dynamodb.DescribeTableInput{
		TableName: aws.String(d.table),
	})
	if err != nil {
		return fmt.Errorf("describe table %q: %w", d.table, err)
	}
	tbl := out.Table
	enabled := tbl.StreamSpecification != nil && aws.ToBool(tbl.StreamSpecification.StreamEnabled)
	correctView := tbl.StreamSpecification != nil &&
		tbl.StreamSpecification.StreamViewType == types.StreamViewTypeNewAndOldImages
	if !enabled || !correctView {
		_, err = d.client.UpdateTable(ctx, &dynamodb.UpdateTableInput{
			TableName: aws.String(d.table),
			StreamSpecification: &types.StreamSpecification{
				StreamEnabled:  aws.Bool(true),
				StreamViewType: types.StreamViewTypeNewAndOldImages,
			},
		})
		if err != nil {
			return fmt.Errorf("enable stream on table %q: %w", d.table, err)
		}
	}

	deadline := time.Now().Add(60 * time.Second)
	for {
		out, err := d.client.DescribeTable(ctx, &dynamodb.DescribeTableInput{
			TableName: aws.String(d.table),
		})
		if err == nil && out.Table != nil {
			enabled := out.Table.StreamSpecification != nil &&
				aws.ToBool(out.Table.StreamSpecification.StreamEnabled)
			correctView := out.Table.StreamSpecification != nil &&
				out.Table.StreamSpecification.StreamViewType == types.StreamViewTypeNewAndOldImages
			if enabled && correctView && aws.ToString(out.Table.LatestStreamArn) != "" {
				d.streamARN = aws.ToString(out.Table.LatestStreamArn)
				return nil
			}
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("stream for table %q did not become ready in time", d.table)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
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

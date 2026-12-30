package store

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	streamtypes "github.com/aws/aws-sdk-go-v2/service/dynamodbstreams/types"
)

func decodeStreamRecord(raw streamtypes.Record) (StreamRecord, bool, error) {
	if raw.Dynamodb == nil || raw.Dynamodb.Keys == nil {
		return StreamRecord{}, false, nil
	}
	pk := streamAttrString(raw.Dynamodb.Keys["pk"])
	sk := streamAttrString(raw.Dynamodb.Keys["sk"])
	if sk == "" {
		sk = streamImageString(raw.Dynamodb.NewImage, "sk")
	}
	if sk == "" {
		sk = streamImageString(raw.Dynamodb.OldImage, "sk")
	}
	if sk != recordSK || !strings.HasPrefix(pk, "record#") {
		return StreamRecord{}, false, nil
	}
	rest := strings.TrimPrefix(pk, "record#")
	parts := strings.SplitN(rest, "#", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return StreamRecord{}, false, nil
	}

	newRec, err := decodeStreamImage(raw.Dynamodb.NewImage)
	if err != nil {
		return StreamRecord{}, false, fmt.Errorf("decode stream new image: %w", err)
	}
	oldRec, err := decodeStreamImage(raw.Dynamodb.OldImage)
	if err != nil {
		return StreamRecord{}, false, fmt.Errorf("decode stream old image: %w", err)
	}
	if newRec == nil && oldRec == nil {
		return StreamRecord{}, false, nil
	}

	var createdAt time.Time
	if raw.Dynamodb.ApproximateCreationDateTime != nil {
		createdAt = *raw.Dynamodb.ApproximateCreationDateTime
	}
	return StreamRecord{
		EventID:        aws.ToString(raw.EventID),
		EventName:      string(raw.EventName),
		SequenceNumber: aws.ToString(raw.Dynamodb.SequenceNumber),
		CollectionID:   parts[0],
		RecordID:       parts[1],
		NewRecord:      newRec,
		OldRecord:      oldRec,
		CreatedAt:      createdAt,
	}, true, nil
}

func decodeStreamImage(image map[string]streamtypes.AttributeValue) (map[string]any, error) {
	if len(image) == 0 {
		return nil, nil
	}
	data, ok := image["data"]
	if !ok {
		return nil, nil
	}
	v, err := fromStreamAttr(data)
	if err != nil {
		return nil, err
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("data attribute is %T, want map", v)
	}
	return m, nil
}

func streamImageString(image map[string]streamtypes.AttributeValue, name string) string {
	if len(image) == 0 {
		return ""
	}
	return streamAttrString(image[name])
}

func streamAttrString(av streamtypes.AttributeValue) string {
	if s, ok := av.(*streamtypes.AttributeValueMemberS); ok {
		return s.Value
	}
	return ""
}

func fromStreamAttr(av streamtypes.AttributeValue) (any, error) {
	switch x := av.(type) {
	case nil:
		return nil, nil
	case *streamtypes.AttributeValueMemberS:
		return x.Value, nil
	case *streamtypes.AttributeValueMemberN:
		return json.Number(x.Value), nil
	case *streamtypes.AttributeValueMemberBOOL:
		return x.Value, nil
	case *streamtypes.AttributeValueMemberNULL:
		return nil, nil
	case *streamtypes.AttributeValueMemberL:
		out := make([]any, 0, len(x.Value))
		for _, el := range x.Value {
			v, err := fromStreamAttr(el)
			if err != nil {
				return nil, err
			}
			out = append(out, v)
		}
		return out, nil
	case *streamtypes.AttributeValueMemberM:
		out := make(map[string]any, len(x.Value))
		for k, el := range x.Value {
			v, err := fromStreamAttr(el)
			if err != nil {
				return nil, fmt.Errorf("attribute %q: %w", k, err)
			}
			out[k] = v
		}
		return out, nil
	default:
		return nil, fmt.Errorf("unsupported stream attribute type %T", av)
	}
}

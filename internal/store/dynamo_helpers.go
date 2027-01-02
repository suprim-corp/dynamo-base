package store

import (
	"fmt"

	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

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

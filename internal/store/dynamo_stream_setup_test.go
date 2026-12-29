package store

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

func TestStreamTransitionRequiresActiveTable(t *testing.T) {
	disabled := &types.StreamSpecification{StreamEnabled: aws.Bool(false)}
	ready := &types.StreamSpecification{
		StreamEnabled:  aws.Bool(true),
		StreamViewType: types.StreamViewTypeNewAndOldImages,
	}

	tests := []struct {
		name     string
		table    *types.TableDescription
		disabled bool
		ready    bool
	}{
		{
			name:     "nil table",
			table:    nil,
			disabled: false,
			ready:    false,
		},
		{
			name: "disabled but still updating",
			table: &types.TableDescription{
				TableStatus:         types.TableStatusUpdating,
				StreamSpecification: disabled,
			},
			disabled: false,
			ready:    false,
		},
		{
			name: "disabled and active",
			table: &types.TableDescription{
				TableStatus:         types.TableStatusActive,
				StreamSpecification: disabled,
			},
			disabled: true,
			ready:    false,
		},
		{
			name: "ready but still updating",
			table: &types.TableDescription{
				TableStatus:         types.TableStatusUpdating,
				StreamSpecification: ready,
				LatestStreamArn:     aws.String("arn:aws:dynamodb:local:table/stream"),
			},
			disabled: false,
			ready:    false,
		},
		{
			name: "ready and active",
			table: &types.TableDescription{
				TableStatus:         types.TableStatusActive,
				StreamSpecification: ready,
				LatestStreamArn:     aws.String("arn:aws:dynamodb:local:table/stream"),
			},
			disabled: false,
			ready:    true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := streamDisabledAndTableActive(tt.table); got != tt.disabled {
				t.Fatalf("streamDisabledAndTableActive = %v, want %v", got, tt.disabled)
			}
			if got := streamReadyAndTableActive(tt.table); got != tt.ready {
				t.Fatalf("streamReadyAndTableActive = %v, want %v", got, tt.ready)
			}
		})
	}
}

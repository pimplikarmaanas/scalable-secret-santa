package clients

import (
	"errors"
	"fmt"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

func TestWritesCollided(t *testing.T) {
	cancelled := func(codes ...string) error {
		e := &types.TransactionCanceledException{}
		for _, c := range codes {
			e.CancellationReasons = append(e.CancellationReasons, types.CancellationReason{Code: aws.String(c)})
		}
		return fmt.Errorf("operation error: %w", e)
	}
	if !writesCollided(cancelled("None", "TransactionConflict")) {
		t.Error("a TransactionConflict wasn't recognized")
	}
	if writesCollided(cancelled("ConditionalCheckFailed")) || writesCollided(errors.New("timeout")) || writesCollided(nil) {
		t.Error("another error was taken for a collision")
	}
}

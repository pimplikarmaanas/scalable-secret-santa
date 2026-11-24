package store

import (
	"context"
	"errors"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

// CreateTable makes a table shaped like the real one (infra/lib/resources/dynamodb.ts).
// It's for DynamoDB Local in tests and local runs; in AWS, CDK creates the table.
// An existing table is left alone.
func CreateTable(ctx context.Context, db *dynamodb.Client, name string) error {
	s := aws.String
	_, err := db.CreateTable(ctx, &dynamodb.CreateTableInput{
		TableName:   s(name),
		BillingMode: types.BillingModePayPerRequest,
		AttributeDefinitions: []types.AttributeDefinition{
			{AttributeName: s(AttrPK), AttributeType: types.ScalarAttributeTypeS},
			{AttributeName: s(AttrSK), AttributeType: types.ScalarAttributeTypeS},
			{AttributeName: s(AttrGSI1PK), AttributeType: types.ScalarAttributeTypeS},
			{AttributeName: s(AttrGSI1SK), AttributeType: types.ScalarAttributeTypeS},
		},
		KeySchema: []types.KeySchemaElement{
			{AttributeName: s(AttrPK), KeyType: types.KeyTypeHash},
			{AttributeName: s(AttrSK), KeyType: types.KeyTypeRange},
		},
		GlobalSecondaryIndexes: []types.GlobalSecondaryIndex{{
			IndexName: s(IndexGSI1),
			KeySchema: []types.KeySchemaElement{
				{AttributeName: s(AttrGSI1PK), KeyType: types.KeyTypeHash},
				{AttributeName: s(AttrGSI1SK), KeyType: types.KeyTypeRange},
			},
			Projection: &types.Projection{ProjectionType: types.ProjectionTypeAll},
		}},
	})
	var inUse *types.ResourceInUseException
	if errors.As(err, &inUse) {
		return nil
	}
	return err
}

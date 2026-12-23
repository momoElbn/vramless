package awsx

import (
	"context"

	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
)

// DynamoDB is what Vramless does with the team table (PLAN.md, Phase 12): the
// shared state of a Team-tier stack — members, their context reservations and
// their usage. The table is made by the stack's Terraform (team = true); every
// member uses their own existing credentials, so the table carries no Vramless
// IAM role of its own.
type DynamoDB interface {
	Query(context.Context, *dynamodb.QueryInput, ...func(*dynamodb.Options)) (*dynamodb.QueryOutput, error)
	GetItem(context.Context, *dynamodb.GetItemInput, ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error)
	PutItem(context.Context, *dynamodb.PutItemInput, ...func(*dynamodb.Options)) (*dynamodb.PutItemOutput, error)
	UpdateItem(context.Context, *dynamodb.UpdateItemInput, ...func(*dynamodb.Options)) (*dynamodb.UpdateItemOutput, error)
	DeleteItem(context.Context, *dynamodb.DeleteItemInput, ...func(*dynamodb.Options)) (*dynamodb.DeleteItemOutput, error)
}

// TeamTableName is the DynamoDB table holding a team stack's shared state.
func TeamTableName(stack string) string { return "vramless-" + stack + "-team" }

// TeamTableKey is the partition key of a team table's items: "member:<id>" for
// a member, "usage:<id>:<day>" for a day of usage.
func TeamTableKey(kind, id string) string { return kind + ":" + id }

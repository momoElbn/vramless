package team

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"github.com/momoElbn/vramless/internal/awsx"
)

// Dynamo is a Store in the stack's DynamoDB team table, so every computer
// signed in to the account sees the same team (PLAN.md, Phase 12). The table
// is made by the stack's Terraform (team = true). Members and usage are items
// keyed by a partition key: "member:<id>" and "usage:<day>:<id>".
//
// A join or a context change reads the members, works out the capacity and
// writes in one step. Two members joining at the same instant can both see the
// last slot free; the conditional write below keeps a repeated join from
// landing twice, and the window for a capacity race is a single read-write
// round, which a team of people clicking "join" does not hit. The in-memory
// store is the strict reference for the admission semantics.
type Dynamo struct {
	db    awsx.DynamoDB
	table string
	// heartbeatAfter is how long a heartbeat counts as active.
	heartbeatAfter time.Duration
	now            func() time.Time
}

var _ Store = (*Dynamo)(nil)

// NewDynamo returns a store in the named table. heartbeatAfter defaults to
// DefaultHeartbeatAfter; now to time.Now.
func NewDynamo(db awsx.DynamoDB, table string) *Dynamo {
	return &Dynamo{db: db, table: table, heartbeatAfter: DefaultHeartbeatAfter, now: time.Now}
}

// SetHeartbeatAfter changes how long a heartbeat counts as active; for tests.
func (d *Dynamo) SetHeartbeatAfter(t time.Duration) { d.heartbeatAfter = t }

// SetNow changes the clock; for tests.
func (d *Dynamo) SetNow(f func() time.Time) { d.now = f }

// memberItem is a member as the table holds it.
type memberItem struct {
	PK        string `dynamodbav:"pk"`
	UserID    string `dynamodbav:"userID"`
	Username  string `dynamodbav:"username"`
	Context   int64  `dynamodbav:"context"`
	Heartbeat int64  `dynamodbav:"heartbeat"` // Unix milliseconds
	Joined    int64  `dynamodbav:"joined"`    // Unix milliseconds
	Address   string `dynamodbav:"address,omitempty"`
}

// usageItem is a day of one member's usage.
type usageItem struct {
	PK               string `dynamodbav:"pk"`
	UserID           string `dynamodbav:"userID"`
	Day              string `dynamodbav:"day"`
	Requests         int64  `dynamodbav:"requests"`
	PromptTokens     int64  `dynamodbav:"promptTokens"`
	CompletionTokens int64  `dynamodbav:"completionTokens"`
}

func (d *Dynamo) Join(ctx context.Context, m Member, cap Capacity) (Result, error) {
	if !m.Context.Valid() {
		return Result{}, fmt.Errorf("context %d: use 512K or 1M", int(m.Context))
	}
	members, err := d.list(ctx)
	if err != nil {
		return Result{}, err
	}
	r := admit(members, "", cap)
	if !admits(r, m.Context) {
		return r, nil
	}
	now := d.now().UTC()
	item := memberItem{
		PK:        awsx.TeamTableKey("member", m.UserID),
		UserID:    m.UserID,
		Username:  m.Username,
		Context:   int64(m.Context),
		Heartbeat: now.UnixMilli(),
		Joined:    now.UnixMilli(),
	}
	if m.Address.IsValid() {
		item.Address = m.Address.String()
	}
	av, err := attributevalue.MarshalMap(item)
	if err != nil {
		return Result{}, fmt.Errorf("team: %w", err)
	}
	// attribute_not_exists keeps a repeated join from landing twice.
	_, err = d.db.PutItem(ctx, &dynamodb.PutItemInput{
		TableName:           aws.String(d.table),
		Item:                av,
		ConditionExpression: aws.String("attribute_not_exists(pk)"),
	})
	if err != nil {
		if isConditional(err) {
			return Result{}, fmt.Errorf("%w: %s", ErrExists, m.UserID)
		}
		return Result{}, fmt.Errorf("team: join %s: %w", m.UserID, err)
	}
	r.Admitted = true
	return r, nil
}

func (d *Dynamo) ChangeContext(ctx context.Context, userID string, c Context, cap Capacity) (Result, error) {
	if !c.Valid() {
		return Result{}, fmt.Errorf("context %d: use 512K or 1M", int(c))
	}
	members, err := d.list(ctx)
	if err != nil {
		return Result{}, err
	}
	r := admit(members, userID, cap)
	if !admits(r, c) {
		return r, nil
	}
	_, err = d.db.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName:                 aws.String(d.table),
		Key:                       map[string]types.AttributeValue{"pk": &types.AttributeValueMemberS{Value: awsx.TeamTableKey("member", userID)}},
		UpdateExpression:          aws.String("SET #ctx = :ctx"),
		ExpressionAttributeNames:  map[string]string{"#ctx": "context"},
		ExpressionAttributeValues: map[string]types.AttributeValue{":ctx": &types.AttributeValueMemberN{Value: fmt.Sprint(int64(c))}},
		ConditionExpression:       aws.String("attribute_exists(pk)"),
	})
	if err != nil {
		if isConditional(err) {
			return Result{}, fmt.Errorf("%w: %s", ErrNotFound, userID)
		}
		return Result{}, fmt.Errorf("team: change context %s: %w", userID, err)
	}
	return Result{Admitted: true, Fits512K: r.Fits512K, Fits1M: r.Fits1M}, nil
}

func (d *Dynamo) Leave(ctx context.Context, userID string) error {
	_, err := d.db.DeleteItem(ctx, &dynamodb.DeleteItemInput{
		TableName: aws.String(d.table),
		Key:       map[string]types.AttributeValue{"pk": &types.AttributeValueMemberS{Value: awsx.TeamTableKey("member", userID)}},
		// Usage rows stay for the reports: only the member goes.
	})
	if err != nil {
		return fmt.Errorf("team: leave %s: %w", userID, err)
	}
	return nil
}

func (d *Dynamo) GetMember(ctx context.Context, userID string) (Member, error) {
	out, err := d.db.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: aws.String(d.table),
		Key:       map[string]types.AttributeValue{"pk": &types.AttributeValueMemberS{Value: awsx.TeamTableKey("member", userID)}},
	})
	if err != nil {
		return Member{}, fmt.Errorf("team: get %s: %w", userID, err)
	}
	if out.Item == nil {
		return Member{}, fmt.Errorf("%w: %s", ErrNotFound, userID)
	}
	var item memberItem
	if err := attributevalue.UnmarshalMap(out.Item, &item); err != nil {
		return Member{}, fmt.Errorf("team: read %s: %w", userID, err)
	}
	return d.toMember(item), nil
}

func (d *Dynamo) ListMembers(ctx context.Context) ([]Member, error) {
	members, err := d.list(ctx)
	if err != nil {
		return nil, err
	}
	return members, nil
}

func (d *Dynamo) Heartbeat(ctx context.Context, userID string) error {
	_, err := d.db.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName:        aws.String(d.table),
		Key:              map[string]types.AttributeValue{"pk": &types.AttributeValueMemberS{Value: awsx.TeamTableKey("member", userID)}},
		UpdateExpression: aws.String("SET heartbeat = :hb"),
		// Without it, the last beat of a gateway whose member left would make
		// the member again, with no name and no context.
		ConditionExpression: aws.String("attribute_exists(pk)"),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":hb": &types.AttributeValueMemberN{Value: fmt.Sprint(d.now().UTC().UnixMilli())},
		},
	})
	if err != nil {
		if isConditional(err) {
			return fmt.Errorf("%w: %s", ErrNotFound, userID)
		}
		return fmt.Errorf("team: heartbeat %s: %w", userID, err)
	}
	return nil
}

func (d *Dynamo) SetAddress(ctx context.Context, userID string, addr netip.Addr) error {
	_, err := d.db.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName:                aws.String(d.table),
		Key:                      map[string]types.AttributeValue{"pk": &types.AttributeValueMemberS{Value: awsx.TeamTableKey("member", userID)}},
		UpdateExpression:         aws.String("SET #addr = :addr"),
		ConditionExpression:      aws.String("attribute_exists(pk)"), // as in Heartbeat
		ExpressionAttributeNames: map[string]string{"#addr": "address"},
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":addr": &types.AttributeValueMemberS{Value: addr.String()},
		},
	})
	if err != nil {
		if isConditional(err) {
			return fmt.Errorf("%w: %s", ErrNotFound, userID)
		}
		return fmt.Errorf("team: set the address of %s: %w", userID, err)
	}
	return nil
}

func (d *Dynamo) RecordUsage(ctx context.Context, userID string, prompt, completion int) error {
	day := Day(d.now())
	_, err := d.db.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName: aws.String(d.table),
		Key: map[string]types.AttributeValue{
			"pk": &types.AttributeValueMemberS{Value: awsx.TeamTableKey("usage", day+":"+userID)},
		},
		UpdateExpression:         aws.String("SET userID = :u, #day = :d ADD requests :r, promptTokens :p, completionTokens :c"),
		ExpressionAttributeNames: map[string]string{"#day": "day"}, // a reserved word
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":u": &types.AttributeValueMemberS{Value: userID},
			":d": &types.AttributeValueMemberS{Value: day},
			":r": &types.AttributeValueMemberN{Value: "1"},
			":p": &types.AttributeValueMemberN{Value: fmt.Sprint(int64(prompt))},
			":c": &types.AttributeValueMemberN{Value: fmt.Sprint(int64(completion))},
		},
	})
	if err != nil {
		return fmt.Errorf("team: record usage %s: %w", userID, err)
	}
	return nil
}

func (d *Dynamo) Usage(ctx context.Context, day string) ([]Usage, error) {
	rows, err := d.scan(ctx, "usage:"+day+":")
	if err != nil {
		return nil, fmt.Errorf("team: usage %s: %w", day, err)
	}
	var items []usageItem
	if err := attributevalue.UnmarshalListOfMaps(rows, &items); err != nil {
		return nil, fmt.Errorf("team: read usage %s: %w", day, err)
	}
	res := make([]Usage, 0, len(items))
	for _, it := range items {
		res = append(res, Usage{
			UserID:           it.UserID,
			Day:              it.Day,
			Requests:         int(it.Requests),
			PromptTokens:     int(it.PromptTokens),
			CompletionTokens: int(it.CompletionTokens),
		})
	}
	slices.SortFunc(res, func(a, b Usage) int {
		switch {
		case a.UserID < b.UserID:
			return -1
		case a.UserID > b.UserID:
			return 1
		}
		return 0
	})
	return res, nil
}

func (d *Dynamo) Close() error { return nil }

// scan reads every item whose key starts with prefix. A query can't: DynamoDB
// takes only an exact partition key there. The table is a few rows a member a
// day, so reading it whole is cheap.
func (d *Dynamo) scan(ctx context.Context, prefix string) ([]map[string]types.AttributeValue, error) {
	var rows []map[string]types.AttributeValue
	var from map[string]types.AttributeValue
	for {
		out, err := d.db.Scan(ctx, &dynamodb.ScanInput{
			TableName:        aws.String(d.table),
			ConsistentRead:   aws.Bool(true),
			FilterExpression: aws.String("begins_with(pk, :prefix)"),
			ExpressionAttributeValues: map[string]types.AttributeValue{
				":prefix": &types.AttributeValueMemberS{Value: prefix},
			},
			ExclusiveStartKey: from,
		})
		if err != nil {
			return nil, err
		}
		rows = append(rows, out.Items...)
		if len(out.LastEvaluatedKey) == 0 {
			return rows, nil
		}
		from = out.LastEvaluatedKey
	}
}

// list reads every member with its state computed.
func (d *Dynamo) list(ctx context.Context) ([]Member, error) {
	rows, err := d.scan(ctx, "member:")
	if err != nil {
		return nil, fmt.Errorf("team: list members: %w", err)
	}
	var items []memberItem
	if err := attributevalue.UnmarshalListOfMaps(rows, &items); err != nil {
		return nil, fmt.Errorf("team: read members: %w", err)
	}
	res := make([]Member, 0, len(items))
	for _, it := range items {
		res = append(res, d.toMember(it))
	}
	return res, nil
}

// toMember converts an item, computing its state from the heartbeat.
func (d *Dynamo) toMember(it memberItem) Member {
	m := Member{
		UserID:    it.UserID,
		Username:  it.Username,
		Context:   Context(it.Context),
		Heartbeat: time.UnixMilli(it.Heartbeat).UTC(),
		Joined:    time.UnixMilli(it.Joined).UTC(),
	}
	if a, err := netip.ParseAddr(it.Address); err == nil {
		m.Address = a
	}
	if d.now().Sub(m.Heartbeat) > d.heartbeatAfter {
		m.State = StateOffline
	} else {
		m.State = StateActive
	}
	return m
}

// isConditional reports whether err is a DynamoDB conditional-write failure.
func isConditional(err error) bool {
	var ccb *types.ConditionalCheckFailedException
	return errors.As(err, &ccb)
}

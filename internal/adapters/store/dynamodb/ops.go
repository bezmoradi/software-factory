package dynamodb

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"maps"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	ddb "github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"github.com/bezmoradi/software-factory/internal/core/storage"
)

const (
	putExpression     = "SET d = :d ADD v :one"
	counterExpression = "ADD v :one"
	absentCondition   = "attribute_not_exists(pk)"
	versionCondition  = "v = :want"
	conditionFailed   = "ConditionalCheckFailed"
	transactionClash  = "TransactionConflict"
	transactionTries  = 4
	clashPause        = 50 * time.Millisecond
)

func (s *Store) Get(ctx context.Context, key storage.Key) (storage.Item, bool, error) {
	if err := storage.CheckKey(key); err != nil {
		return storage.Item{}, false, err
	}
	ctx, cancel := context.WithTimeout(ctx, callFor)
	defer cancel()
	out, err := s.api.GetItem(ctx, &ddb.GetItemInput{TableName: aws.String(s.name), Key: keyOf(key), ConsistentRead: aws.Bool(true)})
	if err != nil {
		return storage.Item{}, false, fmt.Errorf("%s: a read failed: %w", s.name, err)
	}
	if len(out.Item) == 0 {
		return storage.Item{}, false, nil
	}
	item, err := decode(out.Item)
	if err != nil {
		return storage.Item{}, false, fmt.Errorf("%s: a read failed: %w", s.name, err)
	}
	return item, true, nil
}

func (s *Store) List(ctx context.Context, part string, q storage.Query) (storage.Page, error) {
	if err := storage.CheckQuery(part, q); err != nil {
		return storage.Page{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, callFor)
	defer cancel()
	in := &ddb.QueryInput{
		TableName:                 aws.String(s.name),
		KeyConditionExpression:    aws.String("pk = :p"),
		ExpressionAttributeValues: map[string]types.AttributeValue{":p": &types.AttributeValueMemberS{Value: part}},
		ScanIndexForward:          aws.Bool(!q.Newest),
		ConsistentRead:            aws.Bool(true),
	}
	if q.Prefix != "" {
		in.KeyConditionExpression = aws.String("pk = :p AND begins_with(sk, :prefix)")
		in.ExpressionAttributeValues[":prefix"] = &types.AttributeValueMemberS{Value: q.Prefix}
	}
	if q.After != "" {
		in.ExclusiveStartKey = keyOf(storage.Key{Part: part, Sort: q.After})
	}
	limit := q.PageLimit()
	var page storage.Page
	size := 0
	for {
		in.Limit = aws.Int32(int32(limit + 1 - len(page.Items)))
		out, err := s.api.Query(ctx, in)
		if err != nil {
			return storage.Page{}, fmt.Errorf("%s: a list failed: %w", s.name, err)
		}
		for _, attrs := range out.Items {
			item, err := decode(attrs)
			if err != nil {
				return storage.Page{}, fmt.Errorf("%s: a list failed: %w", s.name, err)
			}
			if len(page.Items) == limit || (len(page.Items) > 0 && size+item.Size() > storage.MaxPageBytes) {
				page.Next = page.Items[len(page.Items)-1].Key.Sort
				return page, nil
			}
			size += item.Size()
			page.Items = append(page.Items, item)
		}
		if len(out.LastEvaluatedKey) == 0 {
			return page, nil
		}
		in.ExclusiveStartKey = out.LastEvaluatedKey
	}
}

func (s *Store) Apply(ctx context.Context, ops []storage.Op) error {
	if err := storage.Check(ops); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, callFor)
	defer cancel()
	switch len(ops) {
	case 0:
		return nil
	case 1:
		return s.applyOne(ctx, ops[0])
	}
	return s.applyMany(ctx, ops)
}

type condition struct {
	expression *string
	values     map[string]types.AttributeValue
}

func conditionOf(e storage.Expect) condition {
	switch e.Want {
	case storage.WantAbsent:
		return condition{expression: aws.String(absentCondition)}
	case storage.WantVersion:
		return condition{expression: aws.String(versionCondition), values: map[string]types.AttributeValue{":want": number(e.Version)}}
	}
	return condition{}
}

func putValues(op storage.Op, c condition) map[string]types.AttributeValue {
	value := op.Value
	if value == nil {
		value = []byte{}
	}
	values := map[string]types.AttributeValue{":d": &types.AttributeValueMemberB{Value: value}, ":one": number(1)}
	maps.Copy(values, c.values)
	return values
}

func noRetries(o *ddb.Options) {
	o.Retryer = aws.NopRetryer{}
}

func (s *Store) applyOne(ctx context.Context, op storage.Op) error {
	c := conditionOf(op.Expect)
	var err error
	if op.Action == storage.Delete {
		_, err = s.api.DeleteItem(ctx, &ddb.DeleteItemInput{
			TableName:                           aws.String(s.name),
			Key:                                 keyOf(op.Key),
			ConditionExpression:                 c.expression,
			ExpressionAttributeValues:           c.values,
			ReturnValuesOnConditionCheckFailure: types.ReturnValuesOnConditionCheckFailureAllOld,
		}, noRetries)
	} else {
		_, err = s.api.UpdateItem(ctx, &ddb.UpdateItemInput{
			TableName:                           aws.String(s.name),
			Key:                                 keyOf(op.Key),
			UpdateExpression:                    aws.String(putExpression),
			ConditionExpression:                 c.expression,
			ExpressionAttributeValues:           putValues(op, c),
			ReturnValuesOnConditionCheckFailure: types.ReturnValuesOnConditionCheckFailureAllOld,
		}, noRetries)
	}
	if failed, ok := errors.AsType[*types.ConditionalCheckFailedException](err); ok {
		return conflict(op, failed.Item)
	}
	if err != nil {
		return unknown(s.name, err)
	}
	return nil
}

func transactItem(table string, op storage.Op) types.TransactWriteItem {
	c := conditionOf(op.Expect)
	if op.Action == storage.Verify {
		return types.TransactWriteItem{ConditionCheck: &types.ConditionCheck{
			TableName:                           aws.String(table),
			Key:                                 keyOf(op.Key),
			ConditionExpression:                 c.expression,
			ExpressionAttributeValues:           c.values,
			ReturnValuesOnConditionCheckFailure: types.ReturnValuesOnConditionCheckFailureAllOld,
		}}
	}
	if op.Action == storage.Delete {
		return types.TransactWriteItem{Delete: &types.Delete{
			TableName:                           aws.String(table),
			Key:                                 keyOf(op.Key),
			ConditionExpression:                 c.expression,
			ExpressionAttributeValues:           c.values,
			ReturnValuesOnConditionCheckFailure: types.ReturnValuesOnConditionCheckFailureAllOld,
		}}
	}
	return types.TransactWriteItem{Update: &types.Update{
		TableName:                           aws.String(table),
		Key:                                 keyOf(op.Key),
		UpdateExpression:                    aws.String(putExpression),
		ConditionExpression:                 c.expression,
		ExpressionAttributeValues:           putValues(op, c),
		ReturnValuesOnConditionCheckFailure: types.ReturnValuesOnConditionCheckFailureAllOld,
	}}
}

func (s *Store) applyMany(ctx context.Context, ops []storage.Op) error {
	items := make([]types.TransactWriteItem, len(ops))
	for i, op := range ops {
		items[i] = transactItem(s.name, op)
	}
	for try := 1; ; try++ {
		_, err := s.api.TransactWriteItems(ctx, &ddb.TransactWriteItemsInput{TransactItems: items, ClientRequestToken: aws.String(rand.Text())})
		if err == nil {
			return nil
		}
		cancelled, ok := errors.AsType[*types.TransactionCanceledException](err)
		if !ok {
			return unknown(s.name, err)
		}
		for i, r := range cancelled.CancellationReasons {
			if aws.ToString(r.Code) == conditionFailed && i < len(ops) {
				return conflict(ops[i], r.Item)
			}
		}
		if !clashed(cancelled) || try == transactionTries {
			return fmt.Errorf("%s: a write was cancelled: %w", s.name, err)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("%s: a write was cancelled: %w", s.name, err)
		case <-time.After(clashPause << (try - 1)):
		}
	}
}

func clashed(e *types.TransactionCanceledException) bool {
	found := false
	for _, r := range e.CancellationReasons {
		switch aws.ToString(r.Code) {
		case transactionClash:
			found = true
		case "", "None":
		default:
			return false
		}
	}
	return found
}

func unknown(name string, err error) error {
	return fmt.Errorf("%s: a write failed, and it may or may not have landed: %w", name, err)
}

func conflict(op storage.Op, old map[string]types.AttributeValue) error {
	if op.Expect.Want == storage.WantAbsent {
		return fmt.Errorf("%w: %s/%s is already there", storage.ErrConflict, op.Key.Part, op.Key.Sort)
	}
	if len(old) == 0 {
		return fmt.Errorf("%w: %s/%s is missing", storage.ErrConflict, op.Key.Part, op.Key.Sort)
	}
	version, err := versionOf(old)
	if err != nil {
		return fmt.Errorf("%w: %s/%s isn't at version %d", storage.ErrConflict, op.Key.Part, op.Key.Sort, op.Expect.Version)
	}
	return fmt.Errorf("%w: %s/%s is at version %d, not %d", storage.ErrConflict, op.Key.Part, op.Key.Sort, version, op.Expect.Version)
}

func (s *Store) Next(ctx context.Context, key storage.Key) (int64, error) {
	if err := storage.CheckKey(key); err != nil {
		return 0, err
	}
	ctx, cancel := context.WithTimeout(ctx, callFor)
	defer cancel()
	out, err := s.api.UpdateItem(ctx, &ddb.UpdateItemInput{
		TableName:                 aws.String(s.name),
		Key:                       keyOf(key),
		UpdateExpression:          aws.String(counterExpression),
		ExpressionAttributeValues: map[string]types.AttributeValue{":one": number(1)},
		ReturnValues:              types.ReturnValueUpdatedNew,
	})
	if err != nil {
		return 0, fmt.Errorf("%s: a counter failed: %w", s.name, err)
	}
	n, err := versionOf(out.Attributes)
	if err != nil {
		return 0, fmt.Errorf("%s: a counter failed: %w", s.name, err)
	}
	return n, nil
}

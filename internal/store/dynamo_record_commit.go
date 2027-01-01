package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/aws/smithy-go"
)

// RecordWriteOp is the kind of change a RecordWrite applies.
type RecordWriteOp int

const (
	// RecordCreate stores a new record; it fails if the id already exists.
	RecordCreate RecordWriteOp = iota + 1
	// RecordPut overwrites an existing record and reconciles its index entries.
	RecordPut
	// RecordDelete removes a record and its index entries.
	RecordDelete
)

// RecordWrite describes one record change committed by CommitRecordWrites.
type RecordWrite struct {
	Op           RecordWriteOp
	CollectionID string
	// RecordID identifies the record for RecordDelete. Create and put use
	// the id of New.
	RecordID string
	// Old is the stored record a put or delete replaces; its index entries
	// are removed.
	Old map[string]any
	// New is the record stored by a create or put.
	New   map[string]any
	Index RecordIndex
	// ExpectedRev, when set on a put or delete, makes the write fail with
	// ErrRecordModified if the stored rev changed since it was read.
	ExpectedRev string
}

// RecordWriteError reports which write of a CommitRecordWrites call failed
// its condition. Err is ErrConflict, ErrNotFound, ErrRecordModified or
// ErrIndexStateChanged.
type RecordWriteError struct {
	Write int
	Err   error
}

func (e *RecordWriteError) Error() string {
	return fmt.Sprintf("record write %d: %v", e.Write, e.Err)
}

func (e *RecordWriteError) Unwrap() error { return e.Err }

// WriteLimitError reports writes that need more actions than one DynamoDB
// transaction accepts.
type WriteLimitError struct {
	Actions int
	Limit   int
}

func (e *WriteLimitError) Error() string {
	return fmt.Sprintf("the write needs %d DynamoDB write actions, the limit is %d", e.Actions, e.Limit)
}

var (
	// ErrTransactionRejected wraps a DynamoDB ValidationException for a
	// transaction, for example one larger than 4 MB.
	ErrTransactionRejected = errors.New("transaction rejected by DynamoDB")
	// ErrTransactionConflict reports a transaction cancelled because another
	// transaction was writing one of its items at the same time.
	ErrTransactionConflict = errors.New("transaction conflict")
)

type actionKind int

const (
	actionGuard actionKind = iota
	actionPrimary
	actionIndex
)

type actionOwner struct {
	write int
	kind  actionKind
}

// CommitRecordWrites applies every write in one TransactWriteItems call, so
// either all of them are stored or none is. Each collection touched gets one
// index-state guard, taken from its first write. Writes must target distinct
// records.
func (d *Dynamo) CommitRecordWrites(ctx context.Context, writes []RecordWrite) error {
	if len(writes) == 0 {
		return nil
	}
	items := make([]types.TransactWriteItem, 0, 2*len(writes))
	owners := make([]actionOwner, 0, 2*len(writes))
	guarded := map[string]RecordIndex{}
	for i, w := range writes {
		if first, ok := guarded[w.CollectionID]; ok {
			// Every write of a collection must be planned against the same
			// index state, or the single guard would not cover it.
			if first.ActiveGen != w.Index.ActiveGen || first.BuildGen != w.Index.BuildGen {
				return &RecordWriteError{Write: i, Err: ErrIndexStateChanged}
			}
			continue
		}
		guarded[w.CollectionID] = w.Index
		if guard, ok := d.indexStateGuard(w.CollectionID, w.Index); ok {
			items = append(items, guard)
			owners = append(owners, actionOwner{write: i, kind: actionGuard})
		}
	}
	for i, w := range writes {
		actions, err := d.recordWriteActions(w)
		if err != nil {
			return &RecordWriteError{Write: i, Err: err}
		}
		for j, action := range actions {
			kind := actionIndex
			if j == 0 {
				kind = actionPrimary
			}
			items = append(items, action)
			owners = append(owners, actionOwner{write: i, kind: kind})
		}
	}
	if len(items) > maxTransactItems {
		return &WriteLimitError{Actions: len(items), Limit: maxTransactItems}
	}

	_, err := d.client.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{TransactItems: items})
	if err == nil {
		return nil
	}
	if failed, ok := conditionalFailureIndex(err); ok && failed < len(owners) {
		owner := owners[failed]
		return &RecordWriteError{Write: owner.write, Err: conditionError(writes[owner.write], owner.kind)}
	}
	if hasCancellationReason(err, "TransactionConflict") {
		return fmt.Errorf("%w: %v", ErrTransactionConflict, err)
	}
	var apiErr smithy.APIError
	if errors.As(err, &apiErr) && apiErr.ErrorCode() == "ValidationException" {
		return fmt.Errorf("%w: %v", ErrTransactionRejected, err)
	}
	return err
}

// commitOne applies a single write and returns the plain condition error
// (ErrConflict, ErrNotFound, ...) instead of a RecordWriteError.
func (d *Dynamo) commitOne(ctx context.Context, w RecordWrite) error {
	err := d.CommitRecordWrites(ctx, []RecordWrite{w})
	var writeErr *RecordWriteError
	if errors.As(err, &writeErr) {
		return writeErr.Err
	}
	return err
}

func conditionError(w RecordWrite, kind actionKind) error {
	if kind == actionGuard {
		return ErrIndexStateChanged
	}
	switch {
	case w.Op == RecordCreate:
		return ErrConflict
	case w.ExpectedRev != "":
		return ErrRecordModified
	default:
		return ErrNotFound
	}
}

func conditionalFailureIndex(err error) (int, bool) {
	var canceled *types.TransactionCanceledException
	if !errors.As(err, &canceled) {
		return 0, false
	}
	for i, reason := range canceled.CancellationReasons {
		if reason.Code != nil && *reason.Code == "ConditionalCheckFailed" {
			return i, true
		}
	}
	return 0, false
}

func hasCancellationReason(err error, code string) bool {
	var canceled *types.TransactionCanceledException
	if !errors.As(err, &canceled) {
		return false
	}
	for _, reason := range canceled.CancellationReasons {
		if reason.Code != nil && *reason.Code == code {
			return true
		}
	}
	return false
}

// IsDefiniteWriteFailure reports whether err from CommitRecordWrites proves
// that nothing was written. Other errors (network failures, timeouts) leave
// the outcome unknown.
func IsDefiniteWriteFailure(err error) bool {
	var writeErr *RecordWriteError
	var limitErr *WriteLimitError
	var canceled *types.TransactionCanceledException
	return errors.As(err, &writeErr) || errors.As(err, &limitErr) ||
		errors.As(err, &canceled) || errors.Is(err, ErrTransactionRejected) ||
		errors.Is(err, ErrTransactionConflict)
}

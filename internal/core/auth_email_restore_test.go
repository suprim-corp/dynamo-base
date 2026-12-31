package core

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/suprim-corp/dynamo-base/internal/mailer"
	"github.com/suprim-corp/dynamo-base/internal/store"
	"github.com/suprim-corp/dynamo-base/internal/testdynamo"
)

type failingPutStore struct {
	store.Store
	failPut bool
}

func (s *failingPutStore) PutRecordIfRev(ctx context.Context, collectionID string, oldRec, rec map[string]any, index store.RecordIndex, expectedRev string) error {
	if s.failPut {
		s.failPut = false
		return errors.New("injected confirmed write failure")
	}
	return s.Store.PutRecordIfRev(ctx, collectionID, oldRec, rec, index, expectedRev)
}

func TestConfirmRestoresTokenWhenWriteFails(t *testing.T) {
	base := testdynamo.New(t, "dynamo_base_core_email_restore")
	wrapped := &failingPutStore{Store: base, failPut: true}
	app := New(wrapped)
	mail := mailer.NewMemory()
	app.SetMailer(mail)
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	app.SetAuthPolicy(AuthPolicy{
		TokenTTL:             time.Hour,
		RequestCooldown:      time.Minute,
		MaxRequestsPerMinute: 100,
		Now:                  func() time.Time { return now },
	})
	ctx := context.Background()
	col, err := app.CreateCollection(ctx, map[string]any{
		"name": "restore_users", "type": "auth", "createRule": "",
	})
	if err != nil {
		t.Fatalf("CreateCollection: %v", err)
	}
	rec, err := app.CreateRecord(ctx, col, map[string]any{
		"email": "restore@example.com", "password": "restore-pass-1", "passwordConfirm": "restore-pass-1",
	}, nil, nil)
	if err != nil {
		t.Fatalf("signup: %v", err)
	}
	rid := strVal(rec, "id")
	if err := app.RequestVerification(ctx, col, "restore@example.com", "198.51.100.40"); err != nil {
		t.Fatalf("RequestVerification: %v", err)
	}
	token := extractMailToken(t, mail.Messages()[0].TextBody, "Verification token:")
	if err := app.ConfirmVerification(ctx, col, token, "198.51.100.40"); err == nil || errors.Is(err, ErrInvalidToken) {
		t.Fatalf("ConfirmVerification with failing write err = %v", err)
	}
	if _, err := base.GetAuthToken(ctx, collectionID(col), rid, authTokenTypeVerification); err != nil {
		t.Fatalf("token was not restored after write failure: %v", err)
	}
	if err := app.ConfirmVerification(ctx, col, token, "198.51.100.40"); err != nil {
		t.Fatalf("ConfirmVerification retry: %v", err)
	}
	stored, err := base.GetRecord(ctx, collectionID(col), rid)
	if err != nil || !boolVal(stored, "verified") {
		t.Fatalf("record after retry = %v err=%v", stored, err)
	}
}

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/suprim-corp/dynamo-base/internal/blobstore"
	"github.com/suprim-corp/dynamo-base/internal/core"
	"github.com/suprim-corp/dynamo-base/internal/migrate"
	"github.com/suprim-corp/dynamo-base/internal/store"
)

const usageText = `dynamo-base is a PocketBase-compatible API running on Amazon DynamoDB.

Usage:
  dynamo-base serve [--http 127.0.0.1:8090]
  dynamo-base superuser upsert <email> <password>
  dynamo-base reindex <collection>
  dynamo-base migrate apply [--dir migrations] [--allow-destructive]
  dynamo-base migrate status [--dir migrations]
  dynamo-base migrate diff [--dir migrations]

Admin UI:
  http://127.0.0.1:8090/_/ (served by the serve command)

Environment:
  DYNAMO_BASE_TABLE     DynamoDB table name (default "dynamo_base")
  AWS_REGION            AWS region (default "us-east-1")
  DYNAMO_BASE_ENDPOINT  custom DynamoDB endpoint (e.g. http://localhost:8001)
  AWS_ACCESS_KEY_ID     AWS credentials (or any other SDK default source)
  AWS_SECRET_ACCESS_KEY
  DYNAMO_BASE_STREAM_INSTANCE_ID  checkpoint scope for multi-instance realtime (default "default")
  DYNAMO_BASE_FILES_BUCKET        private S3 bucket for record files (file storage disabled when empty)
  DYNAMO_BASE_FILES_ENDPOINT      custom S3 endpoint (e.g. MinIO or LocalStack)
  DYNAMO_BASE_METRICS_NAMESPACE   CloudWatch EMF namespace for realtime metrics (empty disables metrics)
  DYNAMO_BASE_WAIT_TIMEOUT_SECONDS table/stream transition wait timeout (default 300)
  DYNAMO_BASE_STREAM_RESUME_SKEW_SECONDS clock skew tolerance for restarted stream scope cutoff (default 120)
  DYNAMO_BASE_MAILER                    account mail driver: disabled, smtp or ses (default disabled)
  DYNAMO_BASE_SMTP_HOST                 SMTP server host (DYNAMO_BASE_MAILER=smtp)
  DYNAMO_BASE_SMTP_PORT                 SMTP port (default 587)
  DYNAMO_BASE_SMTP_USERNAME             optional SMTP username
  DYNAMO_BASE_SMTP_PASSWORD             optional SMTP password
  DYNAMO_BASE_SMTP_FROM                 required From address for SMTP
  DYNAMO_BASE_SMTP_TLS                  use STARTTLS/implicit TLS (default true)
  DYNAMO_BASE_SMTP_TIMEOUT_SECONDS      SMTP dial/IO timeout (default 15)
  DYNAMO_BASE_SES_FROM                  required verified From address for SES
  DYNAMO_BASE_SES_ENDPOINT              optional custom SES endpoint
  DYNAMO_BASE_APP_NAME                  app name shown in account emails (default DynamoBase)
  DYNAMO_BASE_APP_URL                   app base URL used in email links (default http://127.0.0.1:8090)
  DYNAMO_BASE_MAIL_TEMPLATE_DIR         optional directory overriding email templates
  DYNAMO_BASE_AUTH_TOKEN_TTL_SECONDS    account token lifetime (default 259200)
  DYNAMO_BASE_AUTH_COOLDOWN_SECONDS     resend cooldown per email/record (default 60)
  DYNAMO_BASE_AUTH_RATE_LIMIT_PER_MINUTE request attempts per IP per minute (default 20)
  DYNAMO_BASE_AUTH_MAX_CHALLENGE_ATTEMPTS max OTP/MFA/TOTP attempts per challenge (default 5)
  DYNAMO_BASE_AUTH_PEPPER              base64 or hex 32-byte key HMAC-ing OTP codes at rest
  DYNAMO_BASE_TOTP_KEY                 base64 or hex 32-byte key encrypting TOTP secrets at rest
  DYNAMO_BASE_OAUTH2_REDIRECT_URLS     comma-separated exact OAuth2 redirect URL allowlist
  DYNAMO_BASE_LOGS_ENABLED              enable DynamoDB persistence of structured request logs (default true)
  DYNAMO_BASE_LOG_RETENTION_DAYS        log TTL retention in days, 1-365 (default 30)
  DYNAMO_BASE_CORS_ORIGINS              comma-separated CORS origin allowlist
  DYNAMO_BASE_CORS_ALLOW_CREDENTIALS    allow credentialed CORS requests (default false)
  DYNAMO_BASE_MAX_BODY_BYTES            maximum JSON request body bytes (default 4194304)
  DYNAMO_BASE_MAX_UPLOAD_BYTES          maximum multipart upload request bytes (default 67108864)
  DYNAMO_BASE_TRUSTED_PROXIES           comma-separated proxy IPs or CIDRs
`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return errors.New(usageText)
	}
	switch args[0] {
	case "serve":
		return runServe(args[1:])
	case "superuser":
		return runSuperuser(args[1:])
	case "reindex":
		return runReindex(args[1:])
	case "migrate":
		return runMigrate(args[1:])
	case "help", "-h", "--help":
		fmt.Print(usageText)
		return nil
	default:
		return fmt.Errorf("unknown command %q\n\n%s", args[0], usageText)
	}
}

func loadStore(ctx context.Context) (*store.Dynamo, error) {
	cfg, err := store.ConfigFromEnv(os.Getenv("DYNAMO_BASE_TABLE"))
	if err != nil {
		return nil, err
	}
	return store.NewDynamo(ctx, cfg)
}

func loadBlobStore(ctx context.Context) (blobstore.Store, error) {
	bucket := os.Getenv("DYNAMO_BASE_FILES_BUCKET")
	if bucket == "" {
		return nil, nil
	}
	blobs, err := blobstore.NewS3(ctx, blobstore.S3Config{
		Bucket:          bucket,
		Region:          os.Getenv("AWS_REGION"),
		Endpoint:        os.Getenv("DYNAMO_BASE_FILES_ENDPOINT"),
		AccessKeyID:     os.Getenv("AWS_ACCESS_KEY_ID"),
		SecretAccessKey: os.Getenv("AWS_SECRET_ACCESS_KEY"),
	})
	if err != nil {
		return nil, fmt.Errorf("initialize file storage: %w", err)
	}
	return blobs, nil
}

func runReindex(args []string) error {
	if len(args) != 1 {
		return errors.New("usage: dynamo-base reindex <collection>")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	st, err := loadStore(ctx)
	if err != nil {
		return err
	}
	app := core.New(st)

	count, err := app.ReindexCollection(ctx, args[0])
	if err != nil {
		if errors.Is(err, core.ErrNotFound) {
			return fmt.Errorf("collection %q not found", args[0])
		}
		return err
	}
	fmt.Printf("Successfully reindexed %d records of collection %q.\n", count, args[0])
	return nil
}

func runMigrate(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: dynamo-base migrate <apply|status|diff> [--dir migrations] [--allow-destructive]")
	}
	action, dir, allow := args[0], "migrations", false
	for _, arg := range args[1:] {
		if arg == "--allow-destructive" {
			allow = true
			continue
		}
		if strings.HasPrefix(arg, "--dir=") {
			dir = strings.TrimPrefix(arg, "--dir=")
			continue
		}
		if arg == "--dir" && len(args) > 1 {
			return fmt.Errorf("--dir requires a value in the form --dir=PATH")
		}
		return fmt.Errorf("unknown migrate option %q", arg)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	st, err := loadStore(ctx)
	if err != nil {
		return err
	}
	runner := migrate.NewRunner(st, dir)
	blobs, err := loadBlobStore(ctx)
	if err != nil {
		return err
	}
	runner.App.SetBlobStore(blobs)
	switch action {
	case "apply":
		if err := runner.Apply(ctx, allow); err != nil {
			return err
		}
		fmt.Println("Migrations applied successfully.")
		return nil
	case "status":
		if allow {
			return errors.New("--allow-destructive is only valid with migrate apply")
		}
		rows, err := runner.Status(ctx)
		if err != nil {
			return err
		}
		for _, row := range rows {
			status := row.Status
			if row.Drift {
				status += " (drift)"
			}
			fmt.Printf("%06d %-24s %s\n", row.Version, row.Name, status)
		}
		return nil
	case "diff":
		if allow {
			return errors.New("--allow-destructive is only valid with migrate apply")
		}
		changes, err := runner.Diff(ctx)
		if err != nil {
			return err
		}
		for _, change := range changes {
			marker := "~"
			if change.Kind == "added" {
				marker = "+"
			}
			if change.Kind == "removed" {
				marker = "-"
			}
			fmt.Printf("%s %s: %s\n", marker, change.Collection, change.Detail)
		}
		if len(changes) > 0 {
			return errors.New("schema drift detected")
		}
		return nil
	default:
		return errors.New("usage: dynamo-base migrate <apply|status|diff> [--dir migrations] [--allow-destructive]")
	}
}

func runSuperuser(args []string) error {
	const superuserUsage = "usage: dynamo-base superuser upsert <email> <password>"
	if len(args) != 3 || args[0] != "upsert" {
		return errors.New(superuserUsage)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	st, err := loadStore(ctx)
	if err != nil {
		return err
	}
	app := core.New(st)

	if _, err := app.UpsertSuperuser(ctx, args[1], args[2]); err != nil {
		var verr *core.ValidationError
		if errors.As(err, &verr) {
			for field, msg := range verr.Fields {
				return fmt.Errorf("%s: %s", field, msg)
			}
		}
		return err
	}
	fmt.Printf("Successfully saved superuser %q.\n", args[1])
	return nil
}

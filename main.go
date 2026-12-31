package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/suprim-corp/dynamo-base/internal/adminui"
	"github.com/suprim-corp/dynamo-base/internal/api"
	"github.com/suprim-corp/dynamo-base/internal/blobstore"
	"github.com/suprim-corp/dynamo-base/internal/core"
	"github.com/suprim-corp/dynamo-base/internal/mailer"
	"github.com/suprim-corp/dynamo-base/internal/realtime"
	"github.com/suprim-corp/dynamo-base/internal/store"
)

const usageText = `dynamo-base is a PocketBase-compatible API running on Amazon DynamoDB.

Usage:
  dynamo-base serve [--http 127.0.0.1:8090]
  dynamo-base superuser upsert <email> <password>
  dynamo-base reindex <collection>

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

func runServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	httpAddr := fs.String("http", "127.0.0.1:8090", "HTTP listen address")
	if err := fs.Parse(args); err != nil {
		return err
	}

	apiCfg, err := loadAPIConfig()
	if err != nil {
		return err
	}
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	slog.SetDefault(logger)
	apiCfg.Logger = logger

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	st, err := loadStore(ctx)
	if err != nil {
		return err
	}
	var blobs blobstore.Store
	if bucket := os.Getenv("DYNAMO_BASE_FILES_BUCKET"); bucket != "" {
		s3Store, err := blobstore.NewS3(ctx, blobstore.S3Config{
			Bucket:          bucket,
			Region:          os.Getenv("AWS_REGION"),
			Endpoint:        os.Getenv("DYNAMO_BASE_FILES_ENDPOINT"),
			AccessKeyID:     os.Getenv("AWS_ACCESS_KEY_ID"),
			SecretAccessKey: os.Getenv("AWS_SECRET_ACCESS_KEY"),
		})
		if err != nil {
			return fmt.Errorf("initialize file storage: %w", err)
		}
		blobs = s3Store
	}
	app := core.New(st)
	app.SetBlobStore(blobs)
	logsEnabled, logRetentionDays, err := loadLogDefaults()
	if err != nil {
		return err
	}
	app.SetLogDefaults(logsEnabled, logRetentionDays)
	authPepper, err := loadAuthPepper()
	if err != nil {
		return err
	}
	if len(authPepper) > 0 {
		app.SetOTPPepper(authPepper)
	}
	totpKey, err := loadTOTPKey()
	if err != nil {
		return err
	}
	if len(totpKey) > 0 {
		app.SetTOTPKey(totpKey)
	}
	if raw := strings.TrimSpace(os.Getenv("DYNAMO_BASE_OAUTH2_REDIRECT_URLS")); raw != "" {
		var redirects []string
		for _, redirectURL := range strings.Split(raw, ",") {
			if redirectURL = strings.TrimSpace(redirectURL); redirectURL != "" {
				redirects = append(redirects, redirectURL)
			}
		}
		app.SetOAuth2RedirectURLs(redirects)
	}
	policy, err := loadAuthPolicy()
	if err != nil {
		return err
	}
	app.SetAuthPolicy(policy)
	app.SetAppInfo(os.Getenv("DYNAMO_BASE_APP_NAME"), os.Getenv("DYNAMO_BASE_APP_URL"))
	templates, err := mailer.LoadTemplates(os.Getenv("DYNAMO_BASE_MAIL_TEMPLATE_DIR"))
	if err != nil {
		return fmt.Errorf("initialize mail templates: %w", err)
	}
	app.SetMailTemplates(templates)
	mail, err := mailer.FromEnv(ctx)
	if err != nil {
		return fmt.Errorf("initialize mailer: %w", err)
	}
	if mail != nil {
		app.SetMailer(mail)
	}
	consumerOpts := []realtime.Option{realtime.WithInstanceID(os.Getenv("DYNAMO_BASE_STREAM_INSTANCE_ID"))}
	if namespace := os.Getenv("DYNAMO_BASE_METRICS_NAMESPACE"); namespace != "" {
		consumerOpts = append(consumerOpts, realtime.WithMetricsNamespace(namespace))
	}
	if raw := os.Getenv("DYNAMO_BASE_STREAM_RESUME_SKEW_SECONDS"); raw != "" {
		seconds, parseErr := strconv.Atoi(raw)
		if parseErr != nil || seconds < 0 {
			return fmt.Errorf("invalid DYNAMO_BASE_STREAM_RESUME_SKEW_SECONDS %q: must be a non-negative integer", raw)
		}
		consumerOpts = append(consumerOpts, realtime.WithResumeClockSkew(time.Duration(seconds)*time.Second))
	}
	consumer, err := realtime.NewConsumer(ctx, st, app.PublishRecordChange, consumerOpts...)
	if err != nil {
		return fmt.Errorf("initialize realtime consumer: %w", err)
	}
	go func() {
		if err := consumer.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
			log.Printf("[realtime] consumer stopped: %v", err)
		}
	}()

	handler, err := api.NewWithConfig(app, apiCfg)
	if err != nil {
		return err
	}
	defer handler.Close()

	srv := &http.Server{
		Addr:              *httpAddr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    64 << 10,
		BaseContext: func(net.Listener) context.Context {
			return ctx
		},
	}

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()

	log.Printf("dynamo-base serving on http://%s", *httpAddr)
	log.Printf("admin UI available at http://%s%s", *httpAddr, adminui.BasePath)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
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

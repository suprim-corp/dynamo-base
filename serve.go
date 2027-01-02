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
)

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
	app.SetStartupConfig(startupEnvironmentSnapshot())
	if err := app.Start(ctx); err != nil {
		return fmt.Errorf("run startup hooks: %w", err)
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

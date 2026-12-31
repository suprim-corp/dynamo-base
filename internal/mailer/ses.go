package mailer

import (
	"context"
	"errors"
	"fmt"
	netmail "net/mail"
	"os"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"
	sestypes "github.com/aws/aws-sdk-go-v2/service/sesv2/types"
)

// SESConfig configures delivery through Amazon SES v2. Empty credential fields
// fall back to the default AWS SDK chain.
type SESConfig struct {
	Region          string
	Endpoint        string
	AccessKeyID     string
	SecretAccessKey string
	From            string
}

// SES sends messages through Amazon SES v2.
type SES struct {
	client *sesv2.Client
	from   string
}

// NewSES validates cfg and creates an SES mailer.
func NewSES(ctx context.Context, cfg SESConfig) (*SES, error) {
	from := strings.TrimSpace(cfg.From)
	if from == "" || strings.ContainsAny(from, "\r\n") {
		return nil, errors.New("ses from address is required and must be single-line")
	}
	fromAddr, err := netmail.ParseAddress(from)
	if err != nil {
		return nil, fmt.Errorf("ses from address is invalid: %w", err)
	}
	region := strings.TrimSpace(cfg.Region)
	if region == "" {
		region = firstNonEmpty(os.Getenv("AWS_REGION"), os.Getenv("AWS_DEFAULT_REGION"))
	}
	if region == "" {
		return nil, errors.New("ses region is required; set AWS_REGION or AWS_DEFAULT_REGION")
	}
	accessKey := strings.TrimSpace(cfg.AccessKeyID)
	secretKey := strings.TrimSpace(cfg.SecretAccessKey)
	if (accessKey == "") != (secretKey == "") {
		return nil, errors.New("ses credentials require both access key id and secret access key")
	}
	if accessKey == "" && secretKey == "" {
		envAccess := strings.TrimSpace(os.Getenv("AWS_ACCESS_KEY_ID"))
		envSecret := strings.TrimSpace(os.Getenv("AWS_SECRET_ACCESS_KEY"))
		if (envAccess == "") != (envSecret == "") {
			return nil, errors.New("AWS_ACCESS_KEY_ID and AWS_SECRET_ACCESS_KEY must be set together")
		}
	}
	opts := []func(*awsconfig.LoadOptions) error{awsconfig.WithRegion(region)}
	if accessKey == "" && cfg.Endpoint != "" && os.Getenv("AWS_ACCESS_KEY_ID") == "" {
		accessKey, secretKey = "local", "local"
	}
	if accessKey != "" {
		opts = append(opts, awsconfig.WithCredentialsProvider(
			credentials.NewStaticCredentialsProvider(accessKey, secretKey, ""),
		))
	}
	awsCfg, err := awsconfig.LoadDefaultConfig(ctx, opts...)
	if err != nil {
		return nil, fmt.Errorf("load AWS config: %w", err)
	}
	client := sesv2.NewFromConfig(awsCfg, func(o *sesv2.Options) {
		if cfg.Endpoint != "" {
			o.BaseEndpoint = aws.String(cfg.Endpoint)
		}
	})
	return &SES{client: client, from: fromAddr.Address}, nil
}

// Send delivers msg through SES v2.
func (s *SES) Send(ctx context.Context, msg Message) error {
	if len(msg.To) == 0 {
		return errors.New("ses message has no recipients")
	}
	if strings.ContainsAny(msg.Subject, "\r\n") {
		return errors.New("ses subject must not contain newlines")
	}
	to := make([]string, 0, len(msg.To))
	for _, addr := range msg.To {
		addr = strings.TrimSpace(addr)
		if addr == "" || strings.ContainsAny(addr, "\r\n") {
			return errors.New("ses recipient address is invalid")
		}
		to = append(to, addr)
	}
	_, err := s.client.SendEmail(ctx, &sesv2.SendEmailInput{
		FromEmailAddress: aws.String(s.from),
		Destination:      &sestypes.Destination{ToAddresses: to},
		Content: &sestypes.EmailContent{
			Simple: &sestypes.Message{
				Subject: &sestypes.Content{
					Data:    aws.String(msg.Subject),
					Charset: aws.String("UTF-8"),
				},
				Body: &sestypes.Body{
					Text: &sestypes.Content{
						Data:    aws.String(msg.TextBody),
						Charset: aws.String("UTF-8"),
					},
				},
			},
		},
	})
	if err != nil {
		return fmt.Errorf("ses send email: %w", err)
	}
	return nil
}

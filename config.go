package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/suprim-corp/dynamo-base/internal/api"
)

func loadAPIConfig() (api.Config, error) {
	origins := make([]string, 0)
	if raw := strings.TrimSpace(os.Getenv("DYNAMO_BASE_CORS_ORIGINS")); raw != "" {
		for _, origin := range strings.Split(raw, ",") {
			origin = strings.TrimSpace(origin)
			if origin != "" {
				origins = append(origins, origin)
			}
		}
	}

	allowCredentials := false
	if raw := strings.TrimSpace(os.Getenv("DYNAMO_BASE_CORS_ALLOW_CREDENTIALS")); raw != "" {
		parsed, err := strconv.ParseBool(raw)
		if err != nil {
			return api.Config{}, fmt.Errorf("invalid DYNAMO_BASE_CORS_ALLOW_CREDENTIALS %q: %w", raw, err)
		}
		allowCredentials = parsed
	}

	maxBodyBytes := api.DefaultMaxBodyBytes
	if raw := strings.TrimSpace(os.Getenv("DYNAMO_BASE_MAX_BODY_BYTES")); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || parsed <= 0 {
			return api.Config{}, fmt.Errorf("invalid DYNAMO_BASE_MAX_BODY_BYTES %q: must be a positive integer", raw)
		}
		maxBodyBytes = parsed
	}

	maxUploadBodyBytes := api.DefaultMaxUploadBodyBytes
	if raw := strings.TrimSpace(os.Getenv("DYNAMO_BASE_MAX_UPLOAD_BYTES")); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || parsed <= 0 {
			return api.Config{}, fmt.Errorf("invalid DYNAMO_BASE_MAX_UPLOAD_BYTES %q: must be a positive integer", raw)
		}
		maxUploadBodyBytes = parsed
	}

	return api.NormalizeConfig(api.Config{
		AllowedOrigins:     origins,
		AllowCredentials:   allowCredentials,
		MaxBodyBytes:       maxBodyBytes,
		MaxUploadBodyBytes: maxUploadBodyBytes,
	})
}

package core

import (
	"fmt"
	"time"

	"github.com/suprim-corp/dynamo-base/internal/mailer"
)

func (a *App) renderOTPEmail(col, rec map[string]any, otpID, code string, expires time.Time) (string, string, error) {
	templates := a.mailTemplates
	if templates == nil {
		templates = mailer.DefaultTemplates()
	}
	appName, appURL := a.runtimeAppInfo()
	data := mailer.TemplateData{
		App: mailer.AppInfo{
			Name: appName,
			URL:  appURL,
		},
		Collection: mailer.CollectionInfo{
			ID:   collectionID(col),
			Name: collectionName(col),
			Type: collectionType(col),
		},
		Record:    presentRecord(col, rec, nil, true),
		Email:     strVal(rec, "email"),
		ExpiresAt: expires.UTC().Format(time.RFC3339),
		OTP:       code,
		OTPID:     otpID,
	}
	subject, body, err := templates.Render(mailer.KindOTP, data)
	if err != nil {
		return "", "", fmt.Errorf("render OTP mail: %w", err)
	}
	return subject, body, nil
}

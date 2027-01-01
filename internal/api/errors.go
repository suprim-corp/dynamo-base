package api

import (
	"errors"
	"math"
	"net/http"
	"strconv"

	"github.com/suprim-corp/dynamo-base/internal/blobstore"
	"github.com/suprim-corp/dynamo-base/internal/core"
)

// handleError maps core errors to PocketBase-style HTTP errors.
func (s *Server) handleError(w http.ResponseWriter, r *http.Request, err error, badRequestMessage string) {
	resp, retryAfter := errorResponse(err, badRequestMessage)
	if retryAfter > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
	}
	if resp.Status == http.StatusInternalServerError {
		if state := requestLogStateFromContext(r.Context()); state != nil {
			state.setError(sanitizeErrorForLog(err))
		}
	}
	writeJSON(w, resp.Status, resp)
}

// errorResponse returns the PocketBase-style error body for err and, for rate
// limits, the Retry-After seconds.
func errorResponse(err error, badRequestMessage string) (apiError, int) {
	var verr *core.ValidationError
	if errors.As(err, &verr) {
		data := make(map[string]any, len(verr.Fields))
		for field, msg := range verr.Fields {
			data[field] = fieldError(msg)
		}
		msg := badRequestMessage
		if msg == "" {
			msg = "An error occurred while validating the submitted data."
		}
		return newAPIError(http.StatusBadRequest, msg, data), 0
	}

	var fe *core.ForbiddenError
	if errors.As(err, &fe) {
		return newAPIError(http.StatusForbidden, fe.Message, nil), 0
	}

	var rl *core.RateLimitError
	if errors.As(err, &rl) {
		seconds := int(math.Ceil(rl.RetryAfter.Seconds()))
		if seconds < 1 {
			seconds = 1
		}
		return newAPIError(http.StatusTooManyRequests, "Too many requests.", nil), seconds
	}

	switch {
	case errors.Is(err, core.ErrInvalidOTP):
		return newAPIError(http.StatusBadRequest, "Invalid or expired OTP.", nil), 0
	case errors.Is(err, core.ErrInvalidTOTP):
		return newAPIError(http.StatusBadRequest, "Invalid TOTP code.", nil), 0
	case errors.Is(err, core.ErrInvalidMFA):
		return newAPIError(http.StatusBadRequest, "Invalid or expired MFA session.", nil), 0
	case errors.Is(err, core.ErrMFADifferentMethod):
		return newAPIError(http.StatusBadRequest, "A different authentication method is required.", nil), 0
	case errors.Is(err, core.ErrTOTPNotConfigured):
		return newAPIError(http.StatusServiceUnavailable, "TOTP is not configured.", nil), 0
	case errors.Is(err, core.ErrOTPNotConfigured):
		return newAPIError(http.StatusServiceUnavailable, "OTP is not configured.", nil), 0
	case errors.Is(err, core.ErrOAuth2NotConfigured):
		return newAPIError(http.StatusServiceUnavailable, "OAuth2 authentication is not configured.", nil), 0
	case errors.Is(err, core.ErrOAuth2Exchange):
		return newAPIError(http.StatusBadRequest, "Failed to fetch OAuth2 token.", nil), 0
	case errors.Is(err, core.ErrOAuth2UserInfo):
		return newAPIError(http.StatusBadRequest, "Failed to fetch OAuth2 user.", nil), 0
	case errors.Is(err, core.ErrOAuth2State):
		return newAPIError(http.StatusBadRequest, "Invalid or expired OAuth2 state.", nil), 0
	case errors.Is(err, core.ErrOAuth2EmailRequired):
		return newAPIError(http.StatusBadRequest, "The OAuth2 provider did not return a verified email.", nil), 0
	case errors.Is(err, core.ErrOAuth2AccountConflict):
		return newAPIError(http.StatusBadRequest, "Failed to authenticate.", nil), 0
	case errors.Is(err, core.ErrInvalidToken):
		return newAPIError(http.StatusBadRequest, "Failed to verify token.", map[string]any{
			"token": map[string]any{
				"code":    "validation_invalid_token",
				"message": "Invalid or expired token.",
			},
		}), 0
	case errors.Is(err, core.ErrMailNotConfigured):
		return newAPIError(http.StatusServiceUnavailable, "Mail delivery is not configured.", nil), 0
	case errors.Is(err, core.ErrMailDelivery):
		return newAPIError(http.StatusBadGateway, "Failed to send email.", nil), 0
	case errors.Is(err, blobstore.ErrNotConfigured):
		return newAPIError(http.StatusServiceUnavailable, "File storage is not configured.", nil), 0
	case errors.Is(err, blobstore.ErrNotFound):
		return newAPIError(http.StatusNotFound, "The requested resource wasn't found.", nil), 0
	case errors.Is(err, core.ErrForbidden):
		return newAPIError(http.StatusForbidden, "Only superusers can perform this action.", nil), 0
	case errors.Is(err, core.ErrRecordModified):
		return newAPIError(http.StatusConflict, "The record was modified concurrently. Retry the request.", nil), 0
	case errors.Is(err, core.ErrConflict):
		return newAPIError(http.StatusConflict, "The resource was modified concurrently. Retry the request.", nil), 0
	case errors.Is(err, core.ErrNotFound):
		return newAPIError(http.StatusNotFound, "The requested resource wasn't found.", nil), 0
	case errors.Is(err, core.ErrAuth):
		return newAPIError(http.StatusBadRequest, "Failed to authenticate.", map[string]any{
			"identity": fieldError("Failed to authenticate."),
		}), 0
	}
	return newAPIError(http.StatusInternalServerError, "Something went wrong while processing your request.", nil), 0
}

func newAPIError(status int, message string, data any) apiError {
	if data == nil {
		data = map[string]any{}
	}
	return apiError{Status: status, Message: message, Data: data}
}

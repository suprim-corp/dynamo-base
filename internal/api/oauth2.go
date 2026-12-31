package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/suprim-corp/dynamo-base/internal/core"
)

const (
	oauth2RedirectPath = "/api/oauth2-redirect"
	oauth2SuccessPage  = "<!doctype html><html><body><h1>Auth completed</h1><p>You can close this window and go back to the app.</p></body></html>"
	oauth2FailurePage  = "<!doctype html><html><body><h1>Authentication failed</h1><p>You can close this window and try again.</p></body></html>"
)

func (s *Server) handleAuthWithOAuth2(w http.ResponseWriter, r *http.Request) {
	col, ok := s.loadCollection(w, r)
	if !ok {
		return
	}
	body, err := decodeBody(r)
	if err != nil {
		writeDecodeError(w, err, "An error occurred while loading the submitted data.")
		return
	}
	rawRedirect, _ := body["redirectURL"].(string)
	if strings.TrimSpace(rawRedirect) == "" {
		rawRedirect, _ = body["redirectUrl"].(string)
	}
	redirectURL, err := s.resolveOAuth2RedirectURL(r, rawRedirect)
	if err != nil {
		s.handleError(w, r, err, "An error occurred while validating the submitted data.")
		return
	}
	createData := map[string]any{}
	if raw, exists := body["createData"]; exists && raw != nil {
		m, ok := raw.(map[string]any)
		if !ok {
			writeError(w, http.StatusBadRequest, "An error occurred while validating the submitted data.", map[string]any{
				"createData": fieldError("Must be an object."),
			})
			return
		}
		createData = m
	}
	mfaID, _ := body["mfaId"].(string)
	if mfaID == "" {
		mfaID = r.URL.Query().Get("mfaId")
	}
	provider, _ := body["provider"].(string)
	code, _ := body["code"].(string)
	verifier, _ := body["codeVerifier"].(string)
	state, _ := body["state"].(string)
	token, rec, meta, err := s.app.AuthWithOAuth2(r.Context(), col, core.OAuth2AuthRequest{
		Provider:     provider,
		Code:         code,
		CodeVerifier: verifier,
		RedirectURL:  redirectURL,
		State:        state,
		CreateData:   createData,
		MFAID:        mfaID,
	}, s.clientIP(r))
	var mfaErr *core.MFARequiredError
	if errors.As(err, &mfaErr) {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"mfaId": mfaErr.MfaID})
		return
	}
	if err != nil {
		s.handleError(w, r, err, "Failed to authenticate.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"token":  token,
		"record": rec,
		"meta":   meta,
	})
}

func (s *Server) resolveOAuth2RedirectURL(r *http.Request, raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	requestOrigin := s.requestOrigin(r)
	if raw == "" {
		raw = requestOrigin + oauth2RedirectPath
	}
	normalized, origin, err := normalizeOAuth2Redirect(raw)
	if err != nil {
		return "", &core.ValidationError{Fields: map[string]string{"redirectURL": err.Error()}}
	}
	allowed := s.app.OAuth2RedirectURLs()
	if len(allowed) > 0 {
		for _, candidate := range allowed {
			candidateNormalized, _, err := normalizeOAuth2Redirect(candidate)
			if err == nil && candidateNormalized == normalized {
				return raw, nil
			}
		}
		return "", &core.ValidationError{Fields: map[string]string{"redirectURL": "Redirect URL is not allowed."}}
	}
	if origin == requestOrigin {
		return raw, nil
	}
	if s.app.AppURLConfigured() {
		if appOrigin, err := normalizeOrigin(s.app.AppURL()); err == nil && origin == appOrigin {
			return raw, nil
		}
	}
	return "", &core.ValidationError{Fields: map[string]string{"redirectURL": "Redirect URL is not allowed."}}
}

func normalizeOAuth2Redirect(raw string) (normalized, origin string, err error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Host == "" {
		return "", "", errors.New("must be a valid URL")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", "", errors.New("must use http or https")
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || parsed.Path != oauth2RedirectPath {
		return "", "", errors.New("must point to /api/oauth2-redirect without query or fragment")
	}
	origin, err = normalizeOrigin(parsed.Scheme + "://" + parsed.Host)
	if err != nil {
		return "", "", errors.New("must use a valid origin")
	}
	return origin + oauth2RedirectPath, origin, nil
}

func (s *Server) requestOrigin(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if origin, err := normalizeOrigin(scheme + "://" + r.Host); err == nil {
		return origin
	}
	return scheme + "://" + r.Host
}

func (s *Server) handleOAuth2Redirect(w http.ResponseWriter, r *http.Request) {
	if err := s.app.CheckAuthRate("oauth2-redirect", s.clientIP(r)); err != nil {
		s.handleError(w, r, err, "")
		return
	}
	state, code, providerError := "", "", ""
	if r.Method == http.MethodPost {
		if err := r.ParseForm(); err != nil {
			writeOAuth2RedirectPage(w, false)
			return
		}
		state = r.PostFormValue("state")
		code = r.PostFormValue("code")
		providerError = r.PostFormValue("error")
	} else {
		query := r.URL.Query()
		state = query.Get("state")
		code = query.Get("code")
		providerError = query.Get("error")
	}
	state = strings.TrimSpace(state)
	code = strings.TrimSpace(code)
	providerError = strings.TrimSpace(providerError)
	if state == "" || len(state) > 255 || len(code) > 4096 || len(providerError) > 256 {
		writeOAuth2RedirectPage(w, false)
		return
	}
	if code == "" && providerError == "" {
		writeOAuth2RedirectPage(w, false)
		return
	}
	payload, err := json.Marshal(map[string]any{
		"state": state,
		"code":  code,
		"error": providerError,
	})
	if err != nil {
		writeOAuth2RedirectPage(w, false)
		return
	}
	if !s.app.Realtime().SendOAuth2(state, s.clientIP(r), payload) {
		writeOAuth2RedirectPage(w, false)
		return
	}
	writeOAuth2RedirectPage(w, providerError == "" && code != "")
}

func writeOAuth2RedirectPage(w http.ResponseWriter, success bool) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	page := oauth2FailurePage
	if success {
		page = oauth2SuccessPage
	}
	_, _ = io.WriteString(w, page)
}

package api_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"testing"
)

func TestAuthCollectionAPI(t *testing.T) {
	e := newEnv(t)
	suToken := e.loginSuperuser()

	// Create an auth collection: public signup/list/view, owner-only update.
	status, col := e.do("POST", "/api/collections", suToken, map[string]any{
		"name": "users",
		"type": "auth",
		"fields": []any{
			map[string]any{"name": "name", "type": "text"},
		},
		"listRule":   "",
		"viewRule":   "",
		"createRule": "",
		"updateRule": "id = @request.auth.id",
		"deleteRule": "id = @request.auth.id",
	})
	if status != http.StatusOK {
		t.Fatalf("create auth collection = %d %v", status, col)
	}
	fields, _ := col["fields"].([]any)
	if len(fields) != 7 {
		t.Fatalf("auth collection fields = %d, want 7 (6 system + 1 custom)", len(fields))
	}
	if col["authToken"] == nil || col["passwordAuth"] == nil {
		t.Fatalf("auth defaults missing: %v", col)
	}

	// Public signup.
	status, signup := e.do("POST", "/api/collections/users/records", "", map[string]any{
		"email":           "user@example.com",
		"password":        "user-pass-1",
		"passwordConfirm": "user-pass-1",
		"name":            "User",
	})
	if status != http.StatusOK {
		t.Fatalf("signup = %d %v", status, signup)
	}
	uid, _ := signup["id"].(string)
	if uid == "" || signup["name"] != "User" {
		t.Fatalf("unexpected signup record: %v", signup)
	}
	for _, secret := range []string{"password", "tokenKey"} {
		if _, leaked := signup[secret]; leaked {
			t.Fatalf("%s leaked in signup response: %v", secret, signup)
		}
	}
	if _, shown := signup["email"]; shown {
		t.Fatalf("email should be hidden for guests while emailVisibility=false: %v", signup)
	}

	// Password policy and duplicate email.
	if status, _ := e.do("POST", "/api/collections/users/records", "", map[string]any{
		"email": "short@example.com", "password": "short", "passwordConfirm": "short",
	}); status != http.StatusBadRequest {
		t.Fatalf("short password status = %d, want 400", status)
	}
	if status, _ := e.do("POST", "/api/collections/users/records", "", map[string]any{
		"email": "user@example.com", "password": "another-pass-1", "passwordConfirm": "another-pass-1",
	}); status != http.StatusBadRequest {
		t.Fatalf("duplicate email status = %d, want 400", status)
	}

	// Login.
	status, login := e.do("POST", "/api/collections/users/auth-with-password", "", map[string]any{
		"identity": "user@example.com",
		"password": "user-pass-1",
	})
	if status != http.StatusOK {
		t.Fatalf("login = %d %v", status, login)
	}
	userToken, _ := login["token"].(string)
	if userToken == "" {
		t.Fatalf("login returned no token: %v", login)
	}
	loginRec, _ := login["record"].(map[string]any)
	if loginRec["email"] != "user@example.com" {
		t.Fatalf("auth record should include own email, got %v", loginRec["email"])
	}

	if status, _ := e.do("POST", "/api/collections/users/auth-with-password", "", map[string]any{
		"identity": "user@example.com", "password": "wrong-password",
	}); status != http.StatusBadRequest {
		t.Fatalf("wrong password status = %d, want 400", status)
	}

	// Token refresh.
	status, refreshed := e.do("POST", "/api/collections/users/auth-refresh", userToken, nil)
	if status != http.StatusOK {
		t.Fatalf("refresh = %d %v", status, refreshed)
	}
	refreshToken, _ := refreshed["token"].(string)
	if refreshToken == "" {
		t.Fatalf("refresh returned no token: %v", refreshed)
	}

	// Owner can update own record; guest cannot.
	status, upd := e.do("PATCH", "/api/collections/users/records/"+uid, userToken, map[string]any{"name": "Renamed"})
	if status != http.StatusOK || upd["name"] != "Renamed" {
		t.Fatalf("owner update = %d %v", status, upd)
	}
	if status, _ := e.do("PATCH", "/api/collections/users/records/"+uid, "", map[string]any{"name": "Hacked"}); status != http.StatusNotFound {
		t.Fatalf("guest update status = %d, want 404 (rule failed)", status)
	}

	// Password change via superuser rotates tokenKey and revokes prior tokens.
	status, pwUpd := e.do("PATCH", "/api/collections/users/records/"+uid, suToken, map[string]any{
		"password":        "new-user-pass-1",
		"passwordConfirm": "new-user-pass-1",
	})
	if status != http.StatusOK {
		t.Fatalf("password update = %d %v", status, pwUpd)
	}
	for _, key := range []string{"password", "tokenKey"} {
		if _, leaked := pwUpd[key]; leaked {
			t.Fatalf("%s leaked in update response", key)
		}
	}
	if status, _ := e.do("PATCH", "/api/collections/users/records/"+uid, refreshToken, map[string]any{"name": "After"}); status != http.StatusNotFound {
		t.Fatalf("revoked token update status = %d, want 404", status)
	}
	if status, _ := e.do("POST", "/api/collections/users/auth-with-password", "", map[string]any{
		"identity": "user@example.com", "password": "user-pass-1",
	}); status != http.StatusBadRequest {
		t.Fatalf("old password status = %d, want 400", status)
	}
	status, login2 := e.do("POST", "/api/collections/users/auth-with-password", "", map[string]any{
		"identity": "user@example.com", "password": "new-user-pass-1",
	})
	if status != http.StatusOK {
		t.Fatalf("login with new password = %d %v", status, login2)
	}

	// Public list with filter; email stays hidden for guests.
	status, list := e.do("GET", "/api/collections/users/records?filter="+url.QueryEscape(`name = "Renamed"`), "", nil)
	if status != http.StatusOK || list["totalItems"] != json.Number("1") {
		t.Fatalf("filtered users list = %d %v", status, list)
	}
	items, _ := list["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("users list items = %v", items)
	}
	item := items[0].(map[string]any)
	if _, shown := item["email"]; shown {
		t.Fatalf("email leaked in guest list: %v", item)
	}

	// Owner deletion allowed by deleteRule.
	status, login3 := e.do("POST", "/api/collections/users/auth-with-password", "", map[string]any{
		"identity": "user@example.com", "password": "new-user-pass-1",
	})
	if status != http.StatusOK {
		t.Fatalf("login before delete = %d", status)
	}
	token3 := login3["token"].(string)
	if status, _ := e.do("DELETE", "/api/collections/users/records/"+uid, token3, nil); status != http.StatusNoContent {
		t.Fatalf("owner delete status = %d, want 204", status)
	}
}

package account

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type testAccountStore struct {
	user User
}

func (s *testAccountStore) Register(context.Context, string, string, string) (User, string, error) {
	return s.user, "test-session", nil
}

func (s *testAccountStore) Login(context.Context, string, string) (User, string, error) {
	return s.user, "test-session", nil
}

func (s *testAccountStore) UserForSession(context.Context, string) (User, error) {
	return s.user, nil
}

func (s *testAccountStore) UpdateProfile(context.Context, string, string, string, string, string) (User, error) {
	return s.user, nil
}

func (s *testAccountStore) DeleteSession(context.Context, string) error {
	return nil
}

func TestRegisterCreatesHttpOnlySession(t *testing.T) {
	store := &testAccountStore{user: User{ID: "user-1", Name: "Alex", Email: "alex@example.com"}}
	handler := NewHandler(store)
	request := httptest.NewRequest(http.MethodPost, "/api/register", strings.NewReader(
		`{"name":"Alex","email":"Alex@example.com","password":"password123"}`,
	))
	response := httptest.NewRecorder()

	handler.Register(response, request)

	if response.Code != http.StatusCreated {
		t.Fatalf("expected status %d, got %d: %s", http.StatusCreated, response.Code, response.Body)
	}
	cookie := response.Result().Cookies()[0]
	if cookie.Name != sessionCookie || cookie.Value != "test-session" || !cookie.HttpOnly {
		t.Fatalf("unexpected session cookie: %#v", cookie)
	}
	if strings.Contains(response.Body.String(), "password") {
		t.Fatal("account response must not include password data")
	}
	var body map[string]User
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["user"].Email != store.user.Email {
		t.Fatalf("expected registered user in response, got %#v", body)
	}
}

func TestRequireAuthAddsCurrentUserToRequestContext(t *testing.T) {
	store := &testAccountStore{user: User{ID: "user-1", Name: "Alex", Email: "alex@example.com"}}
	handler := NewHandler(store)
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := UserID(r.Context()); got != store.user.ID {
			t.Errorf("expected user id %q, got %q", store.user.ID, got)
		}
		w.WriteHeader(http.StatusNoContent)
	})
	request := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	request.AddCookie(&http.Cookie{Name: sessionCookie, Value: "test-session"})
	response := httptest.NewRecorder()

	handler.RequireAuth(next).ServeHTTP(response, request)

	if response.Code != http.StatusNoContent {
		t.Fatalf("expected status %d, got %d", http.StatusNoContent, response.Code)
	}
}

func TestOptionalAuthAllowsGuestRequest(t *testing.T) {
	handler := NewHandler(&testAccountStore{user: User{ID: "user-1"}})
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := UserID(r.Context()); got != "" {
			t.Errorf("expected guest request without a user, got %q", got)
		}
		w.WriteHeader(http.StatusNoContent)
	})
	response := httptest.NewRecorder()

	handler.OptionalAuth(next).ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/movies/dune/seats", nil))

	if response.Code != http.StatusNoContent {
		t.Fatalf("expected status %d, got %d", http.StatusNoContent, response.Code)
	}
}

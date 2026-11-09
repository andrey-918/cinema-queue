package booking

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type guestBookingStore struct {
	confirmedName  string
	confirmedEmail string
}

func (*guestBookingStore) Book(booking Booking) (Booking, error) {
	return booking, nil
}

func (*guestBookingStore) ListBookings(context.Context, string) ([]Booking, error) {
	return []Booking{}, nil
}

func (*guestBookingStore) ListUserBookings(context.Context, string, string) ([]Booking, error) {
	return []Booking{}, nil
}

func (s *guestBookingStore) Confirm(_ context.Context, sessionID, userID, guestName, guestEmail string) (Booking, error) {
	s.confirmedName = guestName
	s.confirmedEmail = guestEmail
	return Booking{
		ID:         sessionID,
		MovieID:    "dune",
		SeatID:     "A1",
		GuestName:  guestName,
		GuestEmail: guestEmail,
		Status:     "confirmed",
	}, nil
}

func (*guestBookingStore) Release(context.Context, string, string) error {
	return nil
}

func TestGuestCanConfirmBookingWithContactDetails(t *testing.T) {
	store := &guestBookingStore{}
	handler := NewHandler(NewService(store))
	request := httptest.NewRequest(http.MethodPut, "/sessions/session-1/confirm",
		strings.NewReader(`{"name":"Alex","email":"Alex@example.com"}`))
	request.SetPathValue("sessionID", "session-1")
	response := httptest.NewRecorder()

	handler.ConfirmSession(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d: %s", http.StatusOK, response.Code, response.Body)
	}
	if store.confirmedName != "Alex" || store.confirmedEmail != "alex@example.com" {
		t.Fatalf("guest details were not normalized: %#v", store)
	}
	var result sessionResponse
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Status != "confirmed" || result.MovieID != "dune" || result.SeatID != "A1" {
		t.Fatalf("unexpected confirmation response: %#v", result)
	}
}

func TestGuestCannotConfirmWithoutValidEmail(t *testing.T) {
	store := &guestBookingStore{}
	handler := NewHandler(NewService(store))
	request := httptest.NewRequest(http.MethodPut, "/sessions/session-1/confirm",
		strings.NewReader(`{"name":"Alex","email":"not-an-email"}`))
	request.SetPathValue("sessionID", "session-1")
	response := httptest.NewRecorder()

	handler.ConfirmSession(response, request)

	if response.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, response.Code)
	}
	if store.confirmedEmail != "" {
		t.Fatal("invalid contact details must not reach the booking store")
	}
}

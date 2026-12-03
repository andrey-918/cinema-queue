package booking

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

func TestParseSessionReadsExistingRedisBookingFormat(t *testing.T) {
	session, err := parseSession(`{"ID":"session-1","MovieID":"dune","SeatID":"A1","UserID":"user-1","Status":"confirmed"}`)
	if err != nil {
		t.Fatal(err)
	}
	if session.ID != "session-1" || session.MovieID != "dune" || session.SeatID != "A1" ||
		session.UserID != "user-1" || session.Status != "confirmed" {
		t.Fatalf("unexpected parsed booking: %#v", session)
	}
}

func TestGuestBookingsKeyNormalizesAndHashesEmail(t *testing.T) {
	first := guestBookingsKey("Alex@example.com")
	second := guestBookingsKey(" alex@EXAMPLE.com ")
	if first != second {
		t.Fatalf("expected case/space-insensitive guest index, got %q and %q", first, second)
	}
	if strings.Contains(first, "Alex") || strings.Contains(first, "example.com") {
		t.Fatalf("guest email must not be stored in the Redis key: %q", first)
	}
}

func TestGuestBookingIsListedAfterAccountSignupWithMatchingEmail(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client := redis.NewClient(&redis.Options{Addr: "localhost:6379"})
	t.Cleanup(func() {
		_ = client.Close()
	})
	if err := client.Ping(ctx).Err(); err != nil {
		t.Skipf("Redis is unavailable: %v", err)
	}

	store := NewRedisStore(client)
	movieID := "guest-test-" + uuid.NewString()
	email := "guest-" + uuid.NewString() + "@example.com"
	userID := "guest-claim-test-" + uuid.NewString()
	seatKey := fmt.Sprintf("seat:%s:A1", movieID)
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cleanupCancel()
		_ = client.Del(cleanupCtx, seatKey).Err()
		_ = client.SRem(cleanupCtx, guestBookingsKey(email), seatKey).Err()
	})

	booking, err := store.Book(Booking{MovieID: movieID, SeatID: "A1"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cleanupCancel()
		_ = client.Del(cleanupCtx, sessionKey(booking.ID)).Err()
	})

	if _, err := store.Confirm(ctx, booking.ID, "", "Alex", email); err != nil {
		t.Fatalf("confirm guest booking: %v", err)
	}
	bookings, err := store.ListUserBookings(ctx, userID, email)
	if err != nil {
		t.Fatalf("list tickets for account email: %v", err)
	}
	if len(bookings) != 1 || bookings[0].GuestEmail != email || bookings[0].GuestName != "Alex" {
		t.Fatalf("guest ticket was not linked to the account email: %#v", bookings)
	}

	if _, err := store.Confirm(ctx, booking.ID, "", "Other", "other@example.com"); !errors.Is(err, ErrBookingAlreadyConfirmed) {
		t.Fatalf("expected a confirmed guest ticket to be immutable, got %v", err)
	}
	otherBookings, err := store.ListUserBookings(ctx, userID, "other@example.com")
	if err != nil {
		t.Fatalf("check that guest ticket wasn't reassigned: %v", err)
	}
	if len(otherBookings) != 0 {
		t.Fatalf("guest ticket unexpectedly appeared under another email: %#v", otherBookings)
	}
}

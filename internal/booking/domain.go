package booking

import (
	"context"
	"errors"
	"time"
)

var (
	ErrSeatAlreadyBooked       = errors.New("seat is already taken")
	ErrSessionNotFound         = errors.New("booking session not found")
	ErrBookingOwnerMismatch    = errors.New("booking belongs to another user")
	ErrBookingAlreadyConfirmed = errors.New("booking is already confirmed")
)

type Booking struct {
	ID         string
	MovieID    string
	SeatID     string
	UserID     string
	GuestName  string
	GuestEmail string
	Status     string
	ExpiresAt  time.Time
}

type BookingStore interface {
	Book(b Booking) (Booking, error)
	ListBookings(ctx context.Context, movieID string) ([]Booking, error)
	ListUserBookings(ctx context.Context, userID, email string) ([]Booking, error)

	Confirm(ctx context.Context, sessionID, userID, guestName, guestEmail string) (Booking, error)
	Release(ctx context.Context, sessionID, userID string) error
}

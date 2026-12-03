package booking

import "context"

type Service struct {
	store BookingStore
}

func NewService(store BookingStore) *Service {
	return &Service{store}
}

func (s *Service) Book(b Booking) (Booking, error) {
	return s.store.Book(b)
}

func (s *Service) ListBookings(ctx context.Context, movieID string) ([]Booking, error) {
	return s.store.ListBookings(ctx, movieID)
}

func (s *Service) ListUserBookings(ctx context.Context, userID, email string) ([]Booking, error) {
	return s.store.ListUserBookings(ctx, userID, email)
}

func (s *Service) ConfirmSeat(ctx context.Context, sessionID, userID, guestName, guestEmail string) (Booking, error) {
	return s.store.Confirm(ctx, sessionID, userID, guestName, guestEmail)
}

func (s *Service) ReleaseSeat(ctx context.Context, sessionID string, userID string) error {
	return s.store.Release(ctx, sessionID, userID)
}

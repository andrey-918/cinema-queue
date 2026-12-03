package booking

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"cinema_queue/internal/account"
	"cinema_queue/internal/utils"
)

type handler struct {
	svc *Service
}

func NewHandler(svc *Service) *handler {
	return &handler{svc}
}

func (h *handler) HoldSeat(w http.ResponseWriter, r *http.Request) {
	userID := account.UserID(r.Context())

	session, err := h.svc.Book(Booking{
		UserID:  userID,
		SeatID:  r.PathValue("seatID"),
		MovieID: r.PathValue("movieID"),
	})
	if err != nil {
		writeBookingServiceError(w, err)
		return
	}

	utils.WriteJSON(w, http.StatusCreated, struct {
		SessionID string `json:"session_id"`
		MovieID   string `json:"movie_id"`
		SeatID    string `json:"seat_id"`
		ExpiresAt string `json:"expires_at"`
	}{
		SessionID: session.ID,
		MovieID:   session.MovieID,
		SeatID:    session.SeatID,
		ExpiresAt: session.ExpiresAt.Format(time.RFC3339),
	})
}

func (h *handler) ListSeats(w http.ResponseWriter, r *http.Request) {
	bookings, err := h.svc.ListBookings(r.Context(), r.PathValue("movieID"))
	if err != nil {
		writeBookingError(w, http.StatusInternalServerError, "не удалось загрузить места")
		return
	}

	userID := account.UserID(r.Context())
	seats := make([]seatInfo, 0, len(bookings))
	for _, booking := range bookings {
		seats = append(seats, seatInfo{
			SeatID:    booking.SeatID,
			IsMine:    userID != "" && booking.UserID == userID,
			Booked:    true,
			Confirmed: booking.Status == "confirmed",
		})
	}
	utils.WriteJSON(w, http.StatusOK, seats)
}

func (h *handler) ListMyTickets(w http.ResponseWriter, r *http.Request) {
	bookings, err := h.svc.ListUserBookings(r.Context(), account.UserID(r.Context()), account.UserEmail(r.Context()))
	if err != nil {
		writeBookingError(w, http.StatusInternalServerError, "не удалось загрузить билеты")
		return
	}

	tickets := make([]ticketResponse, 0, len(bookings))
	for _, booking := range bookings {
		tickets = append(tickets, ticketResponse{
			MovieID: booking.MovieID,
			SeatID:  booking.SeatID,
			Status:  booking.Status,
		})
	}
	utils.WriteJSON(w, http.StatusOK, tickets)
}

func (h *handler) ConfirmSession(w http.ResponseWriter, r *http.Request) {
	userID := account.UserID(r.Context())
	var req struct {
		Name  string `json:"name"`
		Email string `json:"email"`
	}
	if userID == "" {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
			writeBookingError(w, http.StatusBadRequest, "укажите имя и email для бронирования")
			return
		}
		req.Name = strings.TrimSpace(req.Name)
		req.Email = strings.ToLower(strings.TrimSpace(req.Email))
		if err := validateGuestContact(req.Name, req.Email); err != nil {
			writeBookingError(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	session, err := h.svc.ConfirmSeat(
		r.Context(),
		r.PathValue("sessionID"),
		userID,
		req.Name,
		req.Email,
	)
	if err != nil {
		writeBookingServiceError(w, err)
		return
	}
	utils.WriteJSON(w, http.StatusOK, sessionResponse{
		SessionID: session.ID,
		MovieID:   session.MovieID,
		SeatID:    session.SeatID,
		UserID:    session.UserID,
		Status:    session.Status,
	})
}

func (h *handler) ReleaseSession(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.ReleaseSeat(r.Context(), r.PathValue("sessionID"), account.UserID(r.Context())); err != nil {
		writeBookingServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type seatInfo struct {
	SeatID    string `json:"seat_id"`
	IsMine    bool   `json:"is_mine"`
	Booked    bool   `json:"booked"`
	Confirmed bool   `json:"confirmed"`
}

type ticketResponse struct {
	MovieID string `json:"movie_id"`
	SeatID  string `json:"seat_id"`
	Status  string `json:"status"`
}

type sessionResponse struct {
	SessionID string `json:"session_id"`
	MovieID   string `json:"movie_id"`
	SeatID    string `json:"seat_id"`
	UserID    string `json:"user_id"`
	Status    string `json:"status"`
}

func writeBookingServiceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrSeatAlreadyBooked), errors.Is(err, ErrBookingAlreadyConfirmed):
		writeBookingError(w, http.StatusConflict, "это место уже занято или бронь уже подтверждена")
	case errors.Is(err, ErrBookingOwnerMismatch):
		writeBookingError(w, http.StatusForbidden, "эта бронь принадлежит другому пользователю")
	case errors.Is(err, ErrSessionNotFound):
		writeBookingError(w, http.StatusNotFound, "бронь не найдена или время резерва истекло")
	default:
		writeBookingError(w, http.StatusInternalServerError, "не удалось выполнить операцию с бронью")
	}
}

func writeBookingError(w http.ResponseWriter, status int, message string) {
	utils.WriteJSON(w, status, map[string]string{"error": message})
}

func validateGuestContact(name, email string) error {
	if name == "" || len(name) > 100 {
		return errors.New("имя должно содержать от 1 до 100 символов")
	}
	if len(email) > 254 {
		return errors.New("email слишком длинный")
	}
	parsed, err := mail.ParseAddress(email)
	if err != nil || parsed.Address != email {
		return errors.New("укажите корректный email")
	}
	return nil
}

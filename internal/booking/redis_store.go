package booking

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

const defaultHoldTTL = 2 * time.Minute

type RedisStore struct {
	rdb *redis.Client
}

func NewRedisStore(rdb *redis.Client) *RedisStore {
	return &RedisStore{rdb: rdb}
}

func sessionKey(id string) string {
	return fmt.Sprintf("session:%s", id)
}

func (s *RedisStore) Book(b Booking) (Booking, error) {
	session, err := s.hold(b)
	if err != nil {
		return Booking{}, err
	}

	log.Printf("Session booked %v", session)

	return session, nil
}

func (s *RedisStore) ListBookings(ctx context.Context, movieID string) ([]Booking, error) {
	pattern := fmt.Sprintf("seat:%s:*", movieID)
	sessions := make([]Booking, 0)

	iter := s.rdb.Scan(ctx, 0, pattern, 0).Iterator()
	for iter.Next(ctx) {
		val, err := s.rdb.Get(ctx, iter.Val()).Result()
		if err != nil {
			if errors.Is(err, redis.Nil) {
				continue
			}
			return nil, fmt.Errorf("read booking: %w", err)
		}
		session, err := parseSession(val)
		if err != nil {
			return nil, fmt.Errorf("decode booking: %w", err)
		}
		sessions = append(sessions, session)
	}
	if err := iter.Err(); err != nil {
		return nil, fmt.Errorf("scan bookings: %w", err)
	}

	return sessions, nil
}

func (s *RedisStore) ListUserBookings(ctx context.Context, userID, email string) ([]Booking, error) {
	var keys []string
	if userID != "" {
		userKeys, err := s.rdb.SMembers(ctx, userBookingsKey(userID)).Result()
		if err != nil {
			return nil, fmt.Errorf("list user booking keys: %w", err)
		}
		keys = append(keys, userKeys...)
	}
	if email != "" {
		guestKeys, err := s.rdb.SMembers(ctx, guestBookingsKey(email)).Result()
		if err != nil {
			return nil, fmt.Errorf("list guest booking keys: %w", err)
		}
		keys = append(keys, guestKeys...)
	}
	if len(keys) == 0 {
		return []Booking{}, nil
	}

	uniqueKeys := make([]string, 0, len(keys))
	seen := make(map[string]struct{}, len(keys))
	for _, key := range keys {
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		uniqueKeys = append(uniqueKeys, key)
	}
	keys = uniqueKeys

	values, err := s.rdb.MGet(ctx, keys...).Result()
	if err != nil {
		return nil, fmt.Errorf("read user bookings: %w", err)
	}
	bookings := make([]Booking, 0, len(values))
	var staleKeys []any
	for i, value := range values {
		raw, ok := value.(string)
		if !ok {
			staleKeys = append(staleKeys, keys[i])
			continue
		}
		booking, err := parseSession(raw)
		if err != nil {
			return nil, fmt.Errorf("decode user booking: %w", err)
		}
		isAccountBooking := userID != "" && booking.UserID == userID
		isGuestBooking := email != "" && strings.EqualFold(booking.GuestEmail, email)
		if (isAccountBooking || isGuestBooking) && booking.Status == "confirmed" {
			bookings = append(bookings, booking)
		} else {
			staleKeys = append(staleKeys, keys[i])
		}
	}
	if len(staleKeys) > 0 {
		pipe := s.rdb.Pipeline()
		if userID != "" {
			pipe.SRem(ctx, userBookingsKey(userID), staleKeys...)
		}
		if email != "" {
			pipe.SRem(ctx, guestBookingsKey(email), staleKeys...)
		}
		if _, err := pipe.Exec(ctx); err != nil {
			return nil, fmt.Errorf("clean up booking indexes: %w", err)
		}
	}
	return bookings, nil
}

func (s *RedisStore) hold(b Booking) (Booking, error) {
	id := uuid.New().String()
	now := time.Now()
	ctx := context.Background()
	key := fmt.Sprintf("seat:%s:%s", b.MovieID, b.SeatID)

	b.ID = id
	b.Status = "held"
	b.ExpiresAt = now.Add(defaultHoldTTL)
	val, err := json.Marshal(b)
	if err != nil {
		return Booking{}, fmt.Errorf("encode booking: %w", err)
	}

	res := s.rdb.SetArgs(ctx, key, val, redis.SetArgs{
		Mode: "NX",
		TTL:  defaultHoldTTL,
	})
	if err := res.Err(); err != nil && err != redis.Nil {
		return Booking{}, fmt.Errorf("hold seat: %w", err)
	}
	if res.Val() != "OK" {
		return Booking{}, ErrSeatAlreadyBooked
	}

	if err := s.rdb.Set(ctx, sessionKey(id), key, defaultHoldTTL).Err(); err != nil {
		return Booking{}, fmt.Errorf("save booking session: %w", err)
	}

	return b, nil
}

func parseSession(val string) (Booking, error) {
	var data Booking
	if err := json.Unmarshal([]byte(val), &data); err != nil {
		return Booking{}, err
	}
	return Booking{
		ID:         data.ID,
		MovieID:    data.MovieID,
		SeatID:     data.SeatID,
		UserID:     data.UserID,
		GuestName:  data.GuestName,
		GuestEmail: data.GuestEmail,
		Status:     data.Status,
		ExpiresAt:  data.ExpiresAt,
	}, nil
}

func (s *RedisStore) Confirm(ctx context.Context, sessionID, userID, guestName, guestEmail string) (Booking, error) {
	session, _, err := s.getSession(ctx, sessionID, userID)
	if err != nil {
		return Booking{}, err
	}
	if userID == "" {
		session.GuestName = guestName
		session.GuestEmail = guestEmail
	}

	result, err := s.rdb.Eval(ctx, `
		local seatKey = redis.call("GET", KEYS[1])
		if not seatKey then
			return -1
		end
		local data = redis.call("GET", seatKey)
		if not data then
			return -1
		end
		local booking = cjson.decode(data)
		if booking.Status == "confirmed" then
			return -4
		end
		if ARGV[1] ~= "" then
			if booking.UserID ~= ARGV[1] then
				return -2
			end
		else
			if booking.UserID ~= nil and booking.UserID ~= "" then
				return -2
			end
			if ARGV[2] == "" or ARGV[3] == "" then
				return -3
			end
			booking.GuestName = ARGV[2]
			booking.GuestEmail = ARGV[3]
		end
		booking.Status = "confirmed"
		booking.ExpiresAt = nil
		redis.call("PERSIST", seatKey)
		redis.call("PERSIST", KEYS[1])
		redis.call("SET", seatKey, cjson.encode(booking))
		if ARGV[1] ~= "" then
			redis.call("SADD", KEYS[2], seatKey)
		else
			redis.call("SADD", KEYS[3], seatKey)
		end
		return 1
	`, []string{sessionKey(sessionID), userBookingsKey(userID), guestBookingsKey(guestEmail)}, userID, guestName, guestEmail).Int()
	if err != nil {
		return Booking{}, fmt.Errorf("confirm booking: %w", err)
	}
	if result == -2 {
		return Booking{}, ErrBookingOwnerMismatch
	}
	if result == -4 {
		return Booking{}, ErrBookingAlreadyConfirmed
	}
	if result < 0 {
		if result == -3 {
			return Booking{}, errors.New("guest contact details are required")
		}
		return Booking{}, ErrSessionNotFound
	}

	session.Status = "confirmed"
	session.ExpiresAt = time.Time{}
	return session, nil
}

func (s *RedisStore) getSession(ctx context.Context, sessionID string, userID string) (Booking, string, error) {
	sk, err := s.rdb.Get(ctx, sessionKey(sessionID)).Result()
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return Booking{}, "", ErrSessionNotFound
		}
		return Booking{}, "", err
	}

	val, err := s.rdb.Get(ctx, sk).Result()
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return Booking{}, "", ErrSessionNotFound
		}
		return Booking{}, "", err
	}

	session, err := parseSession(val)
	if err != nil {
		return Booking{}, "", err
	}
	if session.UserID != userID {
		return Booking{}, "", ErrBookingOwnerMismatch
	}

	return session, sk, nil
}

func (s *RedisStore) Release(ctx context.Context, sessionID string, userID string) error {
	session, sk, err := s.getSession(ctx, sessionID, userID)
	if err != nil {
		return err
	}
	if session.Status == "confirmed" {
		return ErrBookingAlreadyConfirmed
	}

	if err := s.rdb.Del(ctx, sk, sessionKey(sessionID)).Err(); err != nil {
		return fmt.Errorf("release booking: %w", err)
	}
	return nil
}

func userBookingsKey(userID string) string {
	return fmt.Sprintf("user-bookings:%s", userID)
}

func guestBookingsKey(email string) string {
	emailHash := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(email))))
	return "guest-bookings:" + hex.EncodeToString(emailHash[:])
}

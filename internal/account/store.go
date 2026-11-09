package account

import (
	"context"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

const (
	sessionTTL         = 30 * 24 * time.Hour
	passwordIterations = 210_000
	passwordKeyLength  = 32
	passwordSaltLength = 16
)

var (
	ErrEmailTaken         = errors.New("email is already registered")
	ErrInvalidCredentials = errors.New("invalid email or password")
	ErrSessionNotFound    = errors.New("session not found")
)

type User struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

type userRecord struct {
	User
	PasswordSalt string `json:"password_salt"`
	PasswordHash string `json:"password_hash"`
}

type Store struct {
	rdb *redis.Client
}

func NewStore(rdb *redis.Client) *Store {
	return &Store{rdb: rdb}
}

func (s *Store) Register(ctx context.Context, name, email, password string) (User, string, error) {
	salt, hash, err := passwordHash(password)
	if err != nil {
		return User{}, "", err
	}

	record := userRecord{
		User:         User{ID: uuid.NewString(), Name: name, Email: email},
		PasswordSalt: salt,
		PasswordHash: hash,
	}
	data, err := json.Marshal(record)
	if err != nil {
		return User{}, "", err
	}

	created, err := s.rdb.Eval(ctx, `
		if redis.call("EXISTS", KEYS[1]) == 1 then
			return 0
		end
		redis.call("SET", KEYS[1], ARGV[1])
		redis.call("SET", KEYS[2], ARGV[2])
		return 1
	`, []string{emailKey(email), userKey(record.ID)}, record.ID, data).Int()
	if err != nil {
		return User{}, "", fmt.Errorf("create account: %w", err)
	}
	if created == 0 {
		return User{}, "", ErrEmailTaken
	}

	sessionID, err := s.createSession(ctx, record.ID)
	if err != nil {
		return User{}, "", err
	}
	return record.User, sessionID, nil
}

func (s *Store) Login(ctx context.Context, email, password string) (User, string, error) {
	userID, err := s.rdb.Get(ctx, emailKey(email)).Result()
	if errors.Is(err, redis.Nil) {
		return User{}, "", ErrInvalidCredentials
	}
	if err != nil {
		return User{}, "", fmt.Errorf("find account: %w", err)
	}
	record, err := s.getRecord(ctx, userID)
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return User{}, "", ErrInvalidCredentials
		}
		return User{}, "", fmt.Errorf("load account: %w", err)
	}
	if !verifyPassword(password, record.PasswordSalt, record.PasswordHash) {
		return User{}, "", ErrInvalidCredentials
	}

	sessionID, err := s.createSession(ctx, record.ID)
	if err != nil {
		return User{}, "", err
	}
	return record.User, sessionID, nil
}

func (s *Store) UserForSession(ctx context.Context, sessionID string) (User, error) {
	userID, err := s.rdb.Get(ctx, sessionKey(sessionID)).Result()
	if errors.Is(err, redis.Nil) {
		return User{}, ErrSessionNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("load session: %w", err)
	}

	record, err := s.getRecord(ctx, userID)
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return User{}, ErrSessionNotFound
		}
		return User{}, fmt.Errorf("load account: %w", err)
	}
	return record.User, nil
}

func (s *Store) UpdateProfile(ctx context.Context, userID, name, email, currentPassword, newPassword string) (User, error) {
	record, err := s.getRecord(ctx, userID)
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return User{}, ErrSessionNotFound
		}
		return User{}, fmt.Errorf("load account: %w", err)
	}

	if newPassword != "" {
		if !verifyPassword(currentPassword, record.PasswordSalt, record.PasswordHash) {
			return User{}, ErrInvalidCredentials
		}
		record.PasswordSalt, record.PasswordHash, err = passwordHash(newPassword)
		if err != nil {
			return User{}, err
		}
	}
	oldEmail := record.Email
	record.Name = name
	record.Email = email

	data, err := json.Marshal(record)
	if err != nil {
		return User{}, err
	}

	updated, err := s.rdb.Eval(ctx, `
		if redis.call("GET", KEYS[1]) ~= ARGV[1] then
			return -1
		end
		local owner = redis.call("GET", KEYS[2])
		if owner and owner ~= ARGV[1] then
			return 0
		end
		if KEYS[1] ~= KEYS[2] then
			redis.call("DEL", KEYS[1])
			redis.call("SET", KEYS[2], ARGV[1])
		end
		redis.call("SET", KEYS[3], ARGV[2])
		return 1
	`, []string{emailKey(oldEmail), emailKey(record.Email), userKey(userID)}, userID, data).Int()
	if err != nil {
		return User{}, fmt.Errorf("update account: %w", err)
	}
	if updated == 0 {
		return User{}, ErrEmailTaken
	}
	if updated < 0 {
		return User{}, ErrSessionNotFound
	}
	return record.User, nil
}

func (s *Store) DeleteSession(ctx context.Context, sessionID string) error {
	if err := s.rdb.Del(ctx, sessionKey(sessionID)).Err(); err != nil {
		return fmt.Errorf("delete session: %w", err)
	}
	return nil
}

func (s *Store) getRecord(ctx context.Context, userID string) (userRecord, error) {
	data, err := s.rdb.Get(ctx, userKey(userID)).Bytes()
	if err != nil {
		return userRecord{}, err
	}
	var record userRecord
	if err := json.Unmarshal(data, &record); err != nil {
		return userRecord{}, fmt.Errorf("decode account: %w", err)
	}
	return record, nil
}

func (s *Store) createSession(ctx context.Context, userID string) (string, error) {
	token := make([]byte, 32)
	if _, err := rand.Read(token); err != nil {
		return "", fmt.Errorf("create session token: %w", err)
	}
	sessionID := base64.RawURLEncoding.EncodeToString(token)
	if err := s.rdb.Set(ctx, sessionKey(sessionID), userID, sessionTTL).Err(); err != nil {
		return "", fmt.Errorf("save session: %w", err)
	}
	return sessionID, nil
}

func passwordHash(password string) (string, string, error) {
	salt := make([]byte, passwordSaltLength)
	if _, err := rand.Read(salt); err != nil {
		return "", "", fmt.Errorf("generate password salt: %w", err)
	}
	hash, err := pbkdf2.Key(sha256.New, password, salt, passwordIterations, passwordKeyLength)
	if err != nil {
		return "", "", fmt.Errorf("hash password: %w", err)
	}
	return base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(hash), nil
}

func verifyPassword(password, encodedSalt, encodedHash string) bool {
	salt, err := base64.RawStdEncoding.DecodeString(encodedSalt)
	if err != nil {
		return false
	}
	expected, err := base64.RawStdEncoding.DecodeString(encodedHash)
	if err != nil {
		return false
	}
	actual, err := pbkdf2.Key(sha256.New, password, salt, passwordIterations, len(expected))
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(actual, expected) == 1
}

func userKey(id string) string {
	return "user:" + id
}

func emailKey(email string) string {
	return "user-email:" + strings.ToLower(email)
}

func sessionKey(id string) string {
	return "auth-session:" + id
}

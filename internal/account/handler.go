package account

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"cinema_queue/internal/utils"
)

const sessionCookie = "cinema_session"

type accountStore interface {
	Register(context.Context, string, string, string) (User, string, error)
	Login(context.Context, string, string) (User, string, error)
	UserForSession(context.Context, string) (User, error)
	UpdateProfile(context.Context, string, string, string, string, string) (User, error)
	DeleteSession(context.Context, string) error
}

type Handler struct {
	store accountStore
}

func NewHandler(store accountStore) *Handler {
	return &Handler{store: store}
}

type contextKey struct{}

func UserID(ctx context.Context) string {
	user, ok := ctx.Value(contextKey{}).(User)
	if !ok {
		return ""
	}
	return user.ID
}

func UserEmail(ctx context.Context) string {
	user, ok := ctx.Value(contextKey{}).(User)
	if !ok {
		return ""
	}
	return user.Email
}

func (h *Handler) OptionalAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(sessionCookie)
		if errors.Is(err, http.ErrNoCookie) {
			next.ServeHTTP(w, r)
			return
		}
		if err != nil {
			writeError(w, http.StatusBadRequest, "некорректная сессия")
			return
		}

		user, err := h.store.UserForSession(r.Context(), cookie.Value)
		if errors.Is(err, ErrSessionNotFound) {
			http.SetCookie(w, &http.Cookie{
				Name:     sessionCookie,
				Value:    "",
				Path:     "/",
				HttpOnly: true,
				Secure:   r.TLS != nil,
				SameSite: http.SameSiteLaxMode,
				MaxAge:   -1,
			})
			next.ServeHTTP(w, r)
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "не удалось проверить сессию")
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), contextKey{}, user)))
	})
}

func (h *Handler) RequireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(sessionCookie)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "нужно войти в аккаунт")
			return
		}

		user, err := h.store.UserForSession(r.Context(), cookie.Value)
		if errors.Is(err, ErrSessionNotFound) {
			writeError(w, http.StatusUnauthorized, "сессия истекла, войдите снова")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "не удалось проверить сессию")
			return
		}

		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), contextKey{}, user)))
	})
}

func (h *Handler) Register(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name     string `json:"name"`
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Email = normalizeEmail(req.Email)
	if err := validateProfile(req.Name, req.Email); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(req.Password) < 8 || len(req.Password) > 1024 {
		writeError(w, http.StatusBadRequest, "пароль должен содержать от 8 до 1024 символов")
		return
	}

	user, sessionID, err := h.store.Register(r.Context(), req.Name, req.Email, req.Password)
	if errors.Is(err, ErrEmailTaken) {
		writeError(w, http.StatusConflict, "аккаунт с таким email уже существует")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "не удалось создать аккаунт")
		return
	}
	setSessionCookie(w, r, sessionID)
	utils.WriteJSON(w, http.StatusCreated, map[string]User{"user": user})
}

func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	req.Email = normalizeEmail(req.Email)
	if req.Email == "" || req.Password == "" {
		writeError(w, http.StatusBadRequest, "укажите email и пароль")
		return
	}

	user, sessionID, err := h.store.Login(r.Context(), req.Email, req.Password)
	if errors.Is(err, ErrInvalidCredentials) {
		writeError(w, http.StatusUnauthorized, "неверный email или пароль")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "не удалось выполнить вход")
		return
	}
	setSessionCookie(w, r, sessionID)
	utils.WriteJSON(w, http.StatusOK, map[string]User{"user": user})
}

func (h *Handler) Logout(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie(sessionCookie)
	if err == nil {
		if err := h.store.DeleteSession(r.Context(), cookie.Value); err != nil {
			writeError(w, http.StatusInternalServerError, "не удалось завершить сессию")
			return
		}
	} else if !errors.Is(err, http.ErrNoCookie) {
		writeError(w, http.StatusBadRequest, "некорректная сессия")
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   r.TLS != nil,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) Me(w http.ResponseWriter, r *http.Request) {
	user, ok := r.Context().Value(contextKey{}).(User)
	if !ok {
		writeError(w, http.StatusUnauthorized, "нужно войти в аккаунт")
		return
	}
	utils.WriteJSON(w, http.StatusOK, user)
}

func (h *Handler) UpdateProfile(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name            string `json:"name"`
		Email           string `json:"email"`
		CurrentPassword string `json:"current_password"`
		Password        string `json:"password"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Email = normalizeEmail(req.Email)
	if err := validateProfile(req.Name, req.Email); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.Password != "" && (len(req.Password) < 8 || len(req.Password) > 1024) {
		writeError(w, http.StatusBadRequest, "новый пароль должен содержать от 8 до 1024 символов")
		return
	}
	if req.Password != "" && req.CurrentPassword == "" {
		writeError(w, http.StatusBadRequest, "для смены пароля укажите текущий пароль")
		return
	}

	userID := UserID(r.Context())
	user, err := h.store.UpdateProfile(r.Context(), userID, req.Name, req.Email, req.CurrentPassword, req.Password)
	if errors.Is(err, ErrEmailTaken) {
		writeError(w, http.StatusConflict, "аккаунт с таким email уже существует")
		return
	}
	if errors.Is(err, ErrInvalidCredentials) {
		writeError(w, http.StatusUnauthorized, "текущий пароль указан неверно")
		return
	}
	if errors.Is(err, ErrSessionNotFound) {
		writeError(w, http.StatusUnauthorized, "аккаунт не найден, войдите снова")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "не удалось обновить аккаунт")
		return
	}
	utils.WriteJSON(w, http.StatusOK, user)
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		writeError(w, http.StatusBadRequest, "некорректный JSON")
		return false
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "ожидался один JSON-объект")
		return false
	}
	return true
}

func validateProfile(name, email string) error {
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

func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

func setSessionCookie(w http.ResponseWriter, r *http.Request, sessionID string) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    sessionID,
		Path:     "/",
		HttpOnly: true,
		Secure:   r.TLS != nil,
		SameSite: http.SameSiteLaxMode,
		Expires:  time.Now().Add(sessionTTL),
		MaxAge:   int(sessionTTL.Seconds()),
	})
}

func writeError(w http.ResponseWriter, status int, message string) {
	utils.WriteJSON(w, status, map[string]string{"error": message})
}

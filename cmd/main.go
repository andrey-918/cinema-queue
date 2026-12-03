package main

import (
	"log"
	"net/http"
	"os" // Добавлен для чтения переменных окружения

	"cinema_queue/internal/account"
	"cinema_queue/internal/adapters/redis"
	"cinema_queue/internal/booking"
	"cinema_queue/internal/utils"
	goredis "github.com/redis/go-redis/v9"
)

func main() {
	// Читаем адрес Redis из переменной окружения (для Docker)
	redisAddr := os.Getenv("REDIS_ADDR")
	if redisAddr == "" {
		redisAddr = "localhost:6379" // Запасной вариант для локального запуска
	}
	rdb := redis.NewClient(redisAddr)
	
	if err := http.ListenAndServe(":8080", newMux(rdb)); err != nil {
		log.Fatal(err)
	}
}

func newMux(rdb *goredis.Client) *http.ServeMux {
	mux := http.NewServeMux()

	// ВСЕ ПУТИ ТЕПЕРЬ НАЧИНАЮТСЯ С /cinema-queue
	mux.HandleFunc("GET /cinema-queue/movies", listMovies)
	
	// Раздача статики с обрезкой префикса (чтобы искал файлы в папке static)
	mux.Handle("/cinema-queue/", http.StripPrefix("/cinema-queue/", http.FileServer(http.Dir("static"))))

	accountHandler := account.NewHandler(account.NewStore(rdb))
	mux.HandleFunc("POST /cinema-queue/api/register", accountHandler.Register)
	mux.HandleFunc("POST /cinema-queue/api/login", accountHandler.Login)
	mux.HandleFunc("POST /cinema-queue/api/logout", accountHandler.Logout)

	protectedAPI := http.NewServeMux()
	protectedAPI.HandleFunc("GET /cinema-queue/api/me", accountHandler.Me)
	protectedAPI.HandleFunc("PUT /cinema-queue/api/me", accountHandler.UpdateProfile)

	store := booking.NewRedisStore(rdb)
	svc := booking.NewService(store)
	bookingHandler := booking.NewHandler(svc)

	protectedAPI.HandleFunc("GET /cinema-queue/api/me/tickets", bookingHandler.ListMyTickets)
	mux.Handle("/cinema-queue/api/", accountHandler.RequireAuth(protectedAPI))
	mux.Handle("GET /cinema-queue/movies/{movieID}/seats", accountHandler.OptionalAuth(http.HandlerFunc(bookingHandler.ListSeats)))
	mux.Handle("POST /cinema-queue/movies/{movieID}/seats/{seatID}/hold", accountHandler.OptionalAuth(http.HandlerFunc(bookingHandler.HoldSeat)))
	mux.Handle("PUT /cinema-queue/sessions/{sessionID}/confirm", accountHandler.OptionalAuth(http.HandlerFunc(bookingHandler.ConfirmSession)))
	mux.Handle("DELETE /cinema-queue/sessions/{sessionID}", accountHandler.OptionalAuth(http.HandlerFunc(bookingHandler.ReleaseSession)))

	return mux
}

var movies = []movieResponse{
	{ID: "kolobok", Title: "Последний богатырь. Колобок (2026)", Rows: 5, SeatsPerRow: 5},
	{ID: "dune", Title: "Дюна: Часть вторая", Rows: 8, SeatsPerRow: 8},
	{ID: "chelovek-pauk", Title: "Человек-паук: Новый день", Rows: 10, SeatsPerRow: 8},
	{ID: "odisseya", Title: "Одиссея", Rows: 10, SeatsPerRow: 8},
}

func listMovies(w http.ResponseWriter, r *http.Request) {
	utils.WriteJSON(w, http.StatusOK, movies)
}

type movieResponse struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Rows        int    `json:"rows"`
	SeatsPerRow int    `json:"seats_per_row"`
}
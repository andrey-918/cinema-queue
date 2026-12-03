package main

import (
	"log"
	"net/http"

	"cinema_queue/internal/account"
	"cinema_queue/internal/adapters/redis"
	"cinema_queue/internal/booking"
	"cinema_queue/internal/utils"
	goredis "github.com/redis/go-redis/v9"
)

func main() {
	rdb := redis.NewClient("localhost:6379")
	if err := http.ListenAndServe(":8080", newMux(rdb)); err != nil {
		log.Fatal(err)
	}
}

func newMux(rdb *goredis.Client) *http.ServeMux {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /movies", listMovies)
	mux.Handle("/", http.FileServer(http.Dir("static")))

	accountHandler := account.NewHandler(account.NewStore(rdb))
	mux.HandleFunc("POST /api/register", accountHandler.Register)
	mux.HandleFunc("POST /api/login", accountHandler.Login)
	mux.HandleFunc("POST /api/logout", accountHandler.Logout)

	protectedAPI := http.NewServeMux()
	protectedAPI.HandleFunc("GET /api/me", accountHandler.Me)
	protectedAPI.HandleFunc("PUT /api/me", accountHandler.UpdateProfile)

	store := booking.NewRedisStore(rdb)
	svc := booking.NewService(store)
	bookingHandler := booking.NewHandler(svc)

	protectedAPI.HandleFunc("GET /api/me/tickets", bookingHandler.ListMyTickets)
	mux.Handle("/api/", accountHandler.RequireAuth(protectedAPI))
	mux.Handle("GET /movies/{movieID}/seats", accountHandler.OptionalAuth(http.HandlerFunc(bookingHandler.ListSeats)))
	mux.Handle("POST /movies/{movieID}/seats/{seatID}/hold", accountHandler.OptionalAuth(http.HandlerFunc(bookingHandler.HoldSeat)))
	mux.Handle("PUT /sessions/{sessionID}/confirm", accountHandler.OptionalAuth(http.HandlerFunc(bookingHandler.ConfirmSession)))
	mux.Handle("DELETE /sessions/{sessionID}", accountHandler.OptionalAuth(http.HandlerFunc(bookingHandler.ReleaseSession)))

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

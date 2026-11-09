package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNewMuxRegistersPublicAndProtectedRoutes(t *testing.T) {
	mux := newMux(nil)
	for _, test := range []struct {
		method string
		path   string
		want   string
	}{
		{method: http.MethodGet, path: "/", want: "/"},
		{method: http.MethodGet, path: "/movies", want: "GET /movies"},
		{method: http.MethodGet, path: "/movies/dune/seats", want: "GET /movies/{movieID}/seats"},
		{method: http.MethodPost, path: "/movies/dune/seats/A1/hold", want: "POST /movies/{movieID}/seats/{seatID}/hold"},
		{method: http.MethodPut, path: "/sessions/session-1/confirm", want: "PUT /sessions/{sessionID}/confirm"},
		{method: http.MethodGet, path: "/api/me/tickets", want: "/api/"},
	} {
		request := httptest.NewRequest(test.method, test.path, nil)
		_, got := mux.Handler(request)
		if got != test.want {
			t.Errorf("%s %s matched %q, want %q", test.method, test.path, got, test.want)
		}
	}
}

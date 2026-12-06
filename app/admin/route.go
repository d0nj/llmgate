package route

import (
	"net/http"

	"llmgate/internal/gateway"
)

func GET(w http.ResponseWriter, r *http.Request) {
	gateway.Handler().ServeHTTP(w, r)
}

func POST(w http.ResponseWriter, r *http.Request) {
	gateway.Handler().ServeHTTP(w, r)
}

func OPTIONS(w http.ResponseWriter, r *http.Request) {
	gateway.Handler().ServeHTTP(w, r)
}

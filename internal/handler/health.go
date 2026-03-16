package handler

import (
	"net/http"
)

// Health handles GET /health. Used by Docker HEALTHCHECK and load balancers.
func Health(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
	w.Write([]byte("ok"))
}

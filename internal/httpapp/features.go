package httpapp

import "net/http"

// Features tells the browser which optional server abilities are on.
type Features struct {
	Digikala bool `json:"digikala"`
	AISpecs  bool `json:"aiSpecs"`
	// Interview is the AI needs interview.
	Interview bool `json:"interview"`
}

// RegisterFeatures serves GET /api/features.
func RegisterFeatures(mux *http.ServeMux, f Features) {
	mux.HandleFunc("GET /api/features", func(w http.ResponseWriter, r *http.Request) {
		sendJSON(w, http.StatusOK, f)
	})
}

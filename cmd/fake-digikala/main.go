// Command fake-digikala serves Digikala's search and product endpoints from
// the client's test fixtures, for end-to-end tests. It is never part of the
// runtime image.
//
//	go run ./cmd/fake-digikala -addr :8081 -data internal/digikala/testdata
//
// Every search returns search.json, whatever the query. /v2/product/{id}/
// returns the product*.json fixture with that id, 404 for unknown ids and 500
// for id 999, so failures can be tested.
//
// It also fakes an OpenAI-compatible relay at POST /openai/v1/chat/completions
// for AI spec reading. It answers 401 unless the bearer token equals -llm-key.
// The reply depends on the "Category: <id>" line of the system message: cpu
// (after 1 s) and motherboard (after 1.5 s) get specs, memory a mismatch,
// graphics an HTTP 500 and anything else an empty match.
package main

import (
	"encoding/json"
	"flag"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const failingID = 999

var categoryLine = regexp.MustCompile(`(?m)^Category: (\w+)\s*$`)

func main() {
	addr := flag.String("addr", ":8081", "listen address")
	data := flag.String("data", "internal/digikala/testdata", "fixture directory")
	llmKey := flag.String("llm-key", "test-only-key", "bearer token the fake LLM accepts")
	flag.Parse()

	search, err := os.ReadFile(filepath.Join(*data, "search.json"))
	if err != nil {
		log.Fatal(err)
	}
	products, err := loadProducts(*data)
	if err != nil {
		log.Fatal(err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/search/", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, search)
	})
	mux.HandleFunc("GET /v2/product/{id}/", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		switch {
		case err != nil:
			http.NotFound(w, r)
		case id == failingID:
			http.Error(w, "internal error", http.StatusInternalServerError)
		case products[id] != nil:
			writeJSON(w, products[id])
		default:
			http.NotFound(w, r)
		}
	})
	mux.HandleFunc("POST /openai/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+*llmKey {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var req struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		category := ""
		for _, m := range req.Messages {
			if m.Role == "system" {
				if match := categoryLine.FindStringSubmatch(m.Content); match != nil {
					category = match[1]
				}
			}
		}
		var content string
		switch category {
		case "cpu":
			time.Sleep(time.Second)
			content = "The CPU uses socket AM5.\n```json\n{\"matchesCategory\": true, \"socket\": \"AM5\", \"powerWatts\": 88}\n```"
		case "motherboard":
			time.Sleep(1500 * time.Millisecond)
			content = `{"matchesCategory": true, "socket": "AM5", "memory": "DDR5", "formFactor": "ATX"}`
		case "memory":
			content = `{"matchesCategory": false, "memory": null}`
		case "graphics":
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		default:
			content = `{"matchesCategory": true}`
		}
		reply, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{
			"message": map[string]string{"role": "assistant", "content": content},
		}}})
		writeJSON(w, reply)
	})
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})

	log.Printf("fake-digikala listening on %s with %d products", *addr, len(products))
	server := &http.Server{Addr: *addr, Handler: logRequests(mux), ReadHeaderTimeout: 5 * time.Second}
	log.Fatal(server.ListenAndServe())
}

// loadProducts reads every product*.json fixture and indexes it by product id.
func loadProducts(dir string) (map[int64][]byte, error) {
	files, err := filepath.Glob(filepath.Join(dir, "product*.json"))
	if err != nil {
		return nil, err
	}
	products := map[int64][]byte{}
	for _, file := range files {
		body, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		var fixture struct {
			Data struct {
				Product struct {
					ID int64 `json:"id"`
				} `json:"product"`
			} `json:"data"`
		}
		if err := json.Unmarshal(body, &fixture); err != nil {
			return nil, err
		}
		if fixture.Data.Product.ID > 0 {
			products[fixture.Data.Product.ID] = body
		}
	}
	return products, nil
}

func writeJSON(w http.ResponseWriter, body []byte) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Write(body)
}

func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" {
			log.Printf("%s %s", r.Method, strings.ReplaceAll(r.URL.RequestURI(), "\n", ""))
		}
		next.ServeHTTP(w, r)
	})
}

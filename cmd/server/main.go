package main

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	query "github.com/GiaHuy83/Unified_Query_Search_Library"
	"github.com/GiaHuy83/Unified_Query_Search_Library/meilisearch"
	"github.com/GiaHuy83/Unified_Query_Search_Library/postgres"
)

type queryRequest struct {
	Spec   query.QuerySpec   `json:"spec"`
	Schema query.QuerySchema `json:"schema"`
}

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	port := strings.TrimSpace(os.Getenv("PORT"))
	if port == "" {
		port = "8086"
	}
	apiKey := strings.TrimSpace(os.Getenv("API_KEY"))
	meiliHost := strings.TrimSpace(os.Getenv("MEILISEARCH_HOST"))
	meiliKey := strings.TrimSpace(os.Getenv("MEILISEARCH_API_KEY"))

	var meiliAdapter *meilisearch.Adapter[map[string]any]
	if meiliHost != "" {
		meiliAdapter = meilisearch.NewAdapter[map[string]any](meilisearch.Config{
			Host:    meiliHost,
			APIKey:  meiliKey,
			Timeout: 3 * time.Second,
		}, nil)
	}

	mux := http.NewServeMux()

	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"status":                 "ok",
			"service":                "unified-query",
			"meilisearch_configured": meiliAdapter != nil,
		})
	})

	requireAuth := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if apiKey != "" {
				provided := strings.TrimSpace(r.Header.Get("X-API-Key"))
				if subtle.ConstantTimeCompare([]byte(provided), []byte(apiKey)) != 1 {
					writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
					return
				}
			}
			next(w, r)
		}
	}

	mux.HandleFunc("POST /api/v1/query/validate", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		var req queryRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON body"})
			return
		}
		if err := query.ValidateAndNormalize(&req.Spec, req.Schema); err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"valid": true,
			"spec":  req.Spec,
		})
	}))

	mux.HandleFunc("POST /api/v1/query/build-sql", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		var req queryRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON body"})
			return
		}
		built, err := postgres.BuildSQL(req.Spec, req.Schema)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, built)
	}))

	mux.HandleFunc("POST /api/v1/query/build-meilisearch", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		var req queryRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON body"})
			return
		}
		payload, err := meilisearch.BuildPayload(req.Spec, req.Schema)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, payload)
	}))

	mux.HandleFunc("POST /api/v1/query/search", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		if meiliAdapter == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{
				"error": "MEILISEARCH_HOST is not configured on this server",
			})
			return
		}
		var req queryRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON body"})
			return
		}
		res, err := meiliAdapter.Execute(r.Context(), req.Spec, req.Schema)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
	}))

	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}

	logger.Info("starting unified-query HTTP service", "port", port)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		logger.Error("server failed", "err", err)
		os.Exit(1)
	}
}

func writeError(w http.ResponseWriter, err error) {
	var valErr *query.ValidationError
	if errors.As(err, &valErr) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": valErr.Error()})
		return
	}
	writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

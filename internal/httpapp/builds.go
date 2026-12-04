package httpapp

import (
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"shop-assist/internal/auth"
	"shop-assist/internal/builder"
	"shop-assist/internal/catalog"
	"shop-assist/internal/postgres"
)

type builds struct {
	*accounts
	db *postgres.Store
}

func RegisterBuilds(mux *http.ServeMux, db *postgres.Store, service *auth.Service, origin string, secure bool) {
	b := &builds{accounts: defaultAccounts(service, origin, secure), db: db}
	mux.HandleFunc("GET /api/catalog", b.catalog)
	mux.HandleFunc("POST /api/compatibility", b.mutation(b.compatibility))
	mux.HandleFunc("GET /api/builds", b.owned(b.list))
	mux.HandleFunc("POST /api/builds", b.mutation(b.owned(b.save)))
	mux.HandleFunc("GET /api/builds/{id}", b.owned(b.get))
	mux.HandleFunc("PUT /api/builds/{id}", b.mutation(b.owned(b.save)))
	mux.HandleFunc("DELETE /api/builds/{id}", b.mutation(b.owned(b.remove)))
}

func (b *builds) owned(next func(http.ResponseWriter, *http.Request, int64)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		account, err := b.account(r)
		if err != nil {
			authError(w, err)
			return
		}
		next(w, r, account.ID)
	}
}

func (b *builds) catalog(w http.ResponseWriter, r *http.Request) {
	parts, err := b.db.Catalog(r.Context())
	if err != nil {
		buildError(w, err)
		return
	}
	sendJSON(w, http.StatusOK, parts)
}

func (b *builds) compatibility(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Selections []builder.SelectionInput `json:"selections"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	selections, ok := b.resolve(w, r, input.Selections)
	if !ok {
		return
	}
	total, missing := builder.TotalTomans(selections)
	sendJSON(w, http.StatusOK, struct {
		Checks        []builder.Check `json:"checks"`
		TotalTomans   int64           `json:"totalTomans"`
		MissingPrices int             `json:"missingPrices"`
	}{builder.CheckCompatibility(selections), total, missing})
}

func (b *builds) list(w http.ResponseWriter, r *http.Request, owner int64) {
	result, err := b.db.ListBuilds(r.Context(), owner)
	if err != nil {
		buildError(w, err)
		return
	}
	sendJSON(w, http.StatusOK, result)
}

func (b *builds) get(w http.ResponseWriter, r *http.Request, owner int64) {
	result, err := b.db.GetBuild(r.Context(), owner, r.PathValue("id"))
	if err != nil {
		buildError(w, err)
		return
	}
	sendJSON(w, http.StatusOK, result)
}

func (b *builds) save(w http.ResponseWriter, r *http.Request, owner int64) {
	id := r.PathValue("id")
	if id != "" {
		if _, err := b.db.GetBuild(r.Context(), owner, id); err != nil {
			buildError(w, err)
			return
		}
	}
	var input builder.BuildInput
	if !readJSON(w, r, &input) {
		return
	}
	input.Name = strings.TrimSpace(input.Name)
	if input.Name == "" || utf8.RuneCountInString(input.Name) > 100 {
		apiError(w, http.StatusBadRequest, "invalid_build_name")
		return
	}
	if _, ok := b.resolve(w, r, input.Selections); !ok {
		return
	}
	result, err := b.db.SaveBuild(r.Context(), owner, id, input)
	if err != nil {
		buildError(w, err)
		return
	}
	status := http.StatusOK
	if id == "" {
		status = http.StatusCreated
	}
	sendJSON(w, status, result)
}

func (b *builds) remove(w http.ResponseWriter, r *http.Request, owner int64) {
	if err := b.db.DeleteBuild(r.Context(), owner, r.PathValue("id")); err != nil {
		buildError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (b *builds) resolve(w http.ResponseWriter, r *http.Request, inputs []builder.SelectionInput) ([]builder.Selection, bool) {
	selections := make([]builder.Selection, len(inputs))
	for i, input := range inputs {
		selection := input.Selection
		selection.CustomName = strings.TrimSpace(selection.CustomName)
		selection.Specs = builder.NormalizeSpecs(selection.Specs)
		selection.PriceUpdatedAt = nil
		selections[i] = selection
	}
	if err := builder.ValidateSelections(selections); err != nil {
		apiError(w, http.StatusBadRequest, "invalid_selections")
		return nil, false
	}
	var catalogByID map[string]catalog.Part
	for i, selection := range selections {
		if selection.CatalogID != "" {
			if catalogByID == nil {
				parts, err := b.db.Catalog(r.Context())
				if err != nil {
					buildError(w, err)
					return nil, false
				}
				catalogByID = make(map[string]catalog.Part, len(parts))
				for _, part := range parts {
					catalogByID[part.ID] = part
				}
			}
			part, exists := catalogByID[selection.CatalogID]
			if !exists || part.Category != selection.Category {
				apiError(w, http.StatusBadRequest, "invalid_catalog_part")
				return nil, false
			}
			selection.Specs = part.Specs
		}
		selections[i] = selection
		inputs[i].Selection = selection
	}
	return selections, true
}

func buildError(w http.ResponseWriter, err error) {
	if errors.Is(err, postgres.ErrBuildNotFound) {
		apiError(w, http.StatusNotFound, "build_not_found")
		return
	}
	apiError(w, http.StatusInternalServerError, "internal_error")
}

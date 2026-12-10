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
	"shop-assist/internal/pricing"
)

type builds struct {
	*accounts
	db     *postgres.Store
	signer pricing.Signer
}

func RegisterBuilds(mux *http.ServeMux, db *postgres.Store, service *auth.Service, signer pricing.Signer, origin string, secure bool) {
	b := &builds{accounts: defaultAccounts(service, origin, secure), db: db, signer: signer}
	mux.HandleFunc("GET /api/catalog", b.catalog)
	mux.HandleFunc("GET /api/presets", b.presets)
	mux.HandleFunc("POST /api/compatibility", b.mutation(b.compatibility))
	mux.HandleFunc("POST /api/suggestions", b.mutation(b.suggestions))
	mux.HandleFunc("GET /api/shared/{token}", b.shared)
	mux.HandleFunc("POST /api/builds/{id}/share", b.mutation(b.owned(b.share)))
	mux.HandleFunc("DELETE /api/builds/{id}/share", b.mutation(b.owned(b.unshare)))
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
	sendJSON(w, http.StatusOK, builder.ReviewSelections(selections))
}

func (b *builds) suggestions(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Category   builder.Category         `json:"category"`
		Selections []builder.SelectionInput `json:"selections"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	if !builder.ValidCategory(input.Category) {
		apiError(w, http.StatusBadRequest, "invalid_selections")
		return
	}
	selections, ok := b.resolve(w, r, input.Selections)
	if !ok {
		return
	}
	parts, err := b.db.Catalog(r.Context())
	if err != nil {
		buildError(w, err)
		return
	}
	sendJSON(w, http.StatusOK, catalog.Suggest(parts, input.Category, selections))
}

func (b *builds) presets(w http.ResponseWriter, r *http.Request) {
	parts, err := b.db.Catalog(r.Context())
	if err != nil {
		buildError(w, err)
		return
	}
	presets, err := catalog.Presets(parts)
	if err != nil {
		buildError(w, err)
		return
	}
	type presetView struct {
		catalog.Preset
		Review builder.Review `json:"review"`
	}
	views := make([]presetView, 0, len(presets))
	for _, preset := range presets {
		views = append(views, presetView{preset, builder.ReviewSelections(preset.Selections(parts))})
	}
	sendJSON(w, http.StatusOK, views)
}

func (b *builds) shared(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	if len(token) != 24 {
		apiError(w, http.StatusNotFound, "build_not_found")
		return
	}
	result, err := b.db.SharedBuild(r.Context(), token)
	if err != nil {
		buildError(w, err)
		return
	}
	b.signSnapshots(result.Selections)
	sendJSON(w, http.StatusOK, result.Public())
}

func (b *builds) share(w http.ResponseWriter, r *http.Request, owner int64) {
	token, err := b.db.ShareBuild(r.Context(), owner, r.PathValue("id"))
	if err != nil {
		buildError(w, err)
		return
	}
	sendJSON(w, http.StatusOK, map[string]string{"shareToken": token})
}

func (b *builds) unshare(w http.ResponseWriter, r *http.Request, owner int64) {
	if err := b.db.UnshareBuild(r.Context(), owner, r.PathValue("id")); err != nil {
		buildError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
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
	b.signSnapshots(result.Selections)
	sendJSON(w, http.StatusOK, result)
}

func (b *builds) save(w http.ResponseWriter, r *http.Request, owner int64) {
	id := r.PathValue("id")
	var stored builder.Build
	if id != "" {
		var err error
		if stored, err = b.db.GetBuild(r.Context(), owner, id); err != nil {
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
	if input.BudgetTomans != nil && (*input.BudgetTomans < 0 || *input.BudgetTomans > builder.MaxPriceTomans) {
		apiError(w, http.StatusBadRequest, "invalid_budget")
		return
	}
	if _, ok := b.resolve(w, r, input.Selections); !ok {
		return
	}
	if input.Schema < 2 && needsNewClient(stored) {
		// A tab running code from before several drives would drop them.
		apiError(w, http.StatusConflict, "reload_needed")
		return
	}
	result, err := b.db.SaveBuild(r.Context(), owner, id, input)
	if err != nil {
		buildError(w, err)
		return
	}
	b.signSnapshots(result.Selections)
	status := http.StatusOK
	if id == "" {
		status = http.StatusCreated
	}
	sendJSON(w, status, result)
}

// needsNewClient reports whether a build holds more than one drive or a
// memory count above 1, which clients without schema 2 cannot round-trip.
func needsNewClient(build builder.Build) bool {
	drives := 0
	for _, selection := range build.Selections {
		if selection.Category == builder.Storage {
			drives++
		}
		if selection.Units() > 1 {
			return true
		}
	}
	return drives > 1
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
		// AI marks only make sense for custom parts, and only for fields the
		// specs actually hold; catalog specs are replaced below.
		if selection.CatalogID != "" {
			selection.AIFields = nil
		} else {
			selection.AIFields = builder.KeepAIFields(selection.Specs, selection.AIFields)
		}
		selection.PriceUpdatedAt = nil
		if !b.priceFromQuote(&selection) {
			apiError(w, http.StatusBadRequest, "invalid_quote")
			return nil, false
		}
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

// priceFromQuote makes the signed token the only source of a Digikala price:
// the request's digikala object, priceTomans and priceUpdatedAt are replaced
// by the verified quote. Manual selections lose any Digikala data. Unknown
// sources are left for ValidateSelections to reject.
func (b *builds) priceFromQuote(selection *builder.Selection) bool {
	selection.Digikala = nil
	switch selection.PriceSource {
	case builder.PriceDigikala:
		quote, err := b.signer.Verify(selection.DigikalaToken)
		if err != nil {
			return false
		}
		selection.Digikala = &quote
		selection.PriceTomans = quote.PriceTomans
		if quote.PriceTomans != nil {
			fetched := quote.FetchedAt
			selection.PriceUpdatedAt = &fetched
		}
	case "", builder.PriceManual:
		selection.PriceSource = builder.PriceManual
		selection.DigikalaToken = ""
	}
	return true
}

// signSnapshots gives each stored Digikala snapshot a fresh token, so a
// reopened build or a copy of a shared one can be saved again.
func (b *builds) signSnapshots(selections []builder.Selection) {
	for i, selection := range selections {
		if selection.PriceSource == builder.PriceDigikala && selection.Digikala != nil {
			selections[i].DigikalaToken = b.signer.Sign(*selection.Digikala)
		}
	}
}

func buildError(w http.ResponseWriter, err error) {
	if errors.Is(err, postgres.ErrBuildNotFound) {
		apiError(w, http.StatusNotFound, "build_not_found")
		return
	}
	apiError(w, http.StatusInternalServerError, "internal_error")
}

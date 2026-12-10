// Package mcp exposes the Shop Assist catalog and compatibility engine as a
// Model Context Protocol server. It speaks JSON-RPC 2.0 over stdio for local
// desktop clients and over a stateless HTTP endpoint for the running app.
package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"shop-assist/internal/builder"
	"shop-assist/internal/catalog"
)

const ProtocolVersion = "2025-06-18"

// Source returns the current catalog: the embedded seed for stdio, or the
// database catalog inside the web server.
type Source func(context.Context) ([]catalog.Part, error)

type Server struct {
	source  Source
	version string
}

func New(source Source, version string) *Server {
	return &Server{source: source, version: version}
}

// EmbeddedSource serves the catalog compiled into the binary, so the stdio
// server runs without a database.
func EmbeddedSource(context.Context) ([]catalog.Part, error) { return catalog.Load() }

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

const (
	codeParse          = -32700
	codeInvalidRequest = -32600
	codeMethodNotFound = -32601
	codeInvalidParams  = -32602
	codeInternal       = -32603
)

// Handle processes one JSON-RPC message. It returns nil for notifications,
// which never receive a response.
func (s *Server) Handle(ctx context.Context, raw []byte) []byte {
	var msg request
	if err := json.Unmarshal(raw, &msg); err != nil {
		return encode(response{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcError{codeParse, "parse error"}})
	}
	if msg.JSONRPC != "2.0" || msg.Method == "" {
		return encode(response{JSONRPC: "2.0", ID: idOrNull(msg.ID), Error: &rpcError{codeInvalidRequest, "invalid request"}})
	}
	if len(msg.ID) == 0 {
		return nil // notifications/initialized and other notifications
	}
	result, err := s.dispatch(ctx, msg.Method, msg.Params)
	reply := response{JSONRPC: "2.0", ID: msg.ID}
	var rpcErr *rpcError
	switch {
	case errors.As(err, &rpcErr):
		reply.Error = rpcErr
	case err != nil:
		reply.Error = &rpcError{codeInternal, "internal error"}
	default:
		reply.Result = result
	}
	return encode(reply)
}

func idOrNull(id json.RawMessage) json.RawMessage {
	if len(id) == 0 {
		return json.RawMessage("null")
	}
	return id
}

func encode(value response) []byte {
	data, _ := json.Marshal(value)
	return data
}

func (e *rpcError) Error() string { return e.Message }

func (s *Server) dispatch(ctx context.Context, method string, params json.RawMessage) (any, error) {
	switch method {
	case "initialize":
		return map[string]any{
			"protocolVersion": ProtocolVersion,
			"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
			"serverInfo":      map[string]any{"name": "shop-assist", "title": "Shop Assist PC Builder", "version": s.version},
			"instructions": "Use these tools to plan desktop PC builds: browse curated parts, start from presets, " +
				"and check CPU socket, memory generation, case form factor, cooler socket and power supply compatibility. " +
				"Prices are not part of the catalog; pass priceTomans on selections when the user provides them.",
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": tools}, nil
	case "tools/call":
		var call struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(params, &call); err != nil || call.Name == "" {
			return nil, &rpcError{codeInvalidParams, "tools/call requires a tool name"}
		}
		if len(call.Arguments) == 0 || string(call.Arguments) == "null" {
			call.Arguments = json.RawMessage("{}")
		}
		handler, ok := s.handlers()[call.Name]
		if !ok {
			return nil, &rpcError{codeInvalidParams, "unknown tool: " + call.Name}
		}
		parts, err := s.source(ctx)
		if err != nil {
			return nil, err
		}
		value, err := handler(parts, call.Arguments)
		if err != nil {
			return toolError(err), nil
		}
		return toolResult(value), nil
	}
	return nil, &rpcError{codeMethodNotFound, "method not found: " + method}
}

func toolResult(value map[string]any) map[string]any {
	text, _ := json.MarshalIndent(value, "", "  ")
	return map[string]any{
		"content":           []map[string]any{{"type": "text", "text": string(text)}},
		"structuredContent": value,
		"isError":           false,
	}
}

func toolError(err error) map[string]any {
	return map[string]any{
		"content": []map[string]any{{"type": "text", "text": err.Error()}},
		"isError": true,
	}
}

type handler func([]catalog.Part, json.RawMessage) (map[string]any, error)

func (s *Server) handlers() map[string]handler {
	return map[string]handler{
		"list_categories": listCategories,
		"search_parts":    searchParts,
		"get_presets":     getPresets,
		"check_build":     checkBuild,
		"suggest_parts":   suggestParts,
	}
}

func decodeArgs(raw json.RawMessage, target any) error {
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("invalid arguments: %v", err)
	}
	return nil
}

var specFields = map[builder.Category][]string{
	builder.Case:        {"formFactors"},
	builder.Motherboard: {"socket", "memory", "formFactor"},
	builder.CPU:         {"socket", "powerWatts"},
	builder.Cooler:      {"sockets"},
	builder.Memory:      {"memory"},
	builder.Storage:     {},
	builder.Graphics:    {"powerWatts"},
	builder.Power:       {"wattage"},
}

func listCategories([]catalog.Part, json.RawMessage) (map[string]any, error) {
	categories := make([]map[string]any, 0, len(builder.Categories))
	for i, category := range builder.Categories {
		categories = append(categories, map[string]any{"id": category, "assemblyStep": i + 1, "specFields": specFields[category]})
	}
	return map[string]any{"categories": categories}, nil
}

func searchParts(parts []catalog.Part, raw json.RawMessage) (map[string]any, error) {
	var args struct {
		Category string `json:"category"`
		Query    string `json:"query"`
		Socket   string `json:"socket"`
		Memory   string `json:"memory"`
		Limit    int    `json:"limit"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	if args.Category != "" && !builder.ValidCategory(builder.Category(args.Category)) {
		return nil, fmt.Errorf("unknown category %q", args.Category)
	}
	if args.Limit <= 0 || args.Limit > 50 {
		args.Limit = 20
	}
	query := strings.ToLower(strings.TrimSpace(args.Query))
	filter := builder.NormalizeSpecs(builder.Specs{Socket: args.Socket, Memory: args.Memory})
	result := make([]catalog.Part, 0)
	for _, part := range parts {
		name := strings.ToLower(part.Manufacturer + " " + part.Model + " " + part.ID)
		switch {
		case args.Category != "" && string(part.Category) != args.Category:
		case query != "" && !strings.Contains(name, query):
		case filter.Socket != "" && part.Specs.Socket != filter.Socket && !slices.Contains(part.Specs.Sockets, filter.Socket):
		case filter.Memory != "" && part.Specs.Memory != filter.Memory:
		default:
			result = append(result, part)
		}
		if len(result) == args.Limit {
			break
		}
	}
	return map[string]any{"parts": result, "count": len(result)}, nil
}

func getPresets(parts []catalog.Part, _ json.RawMessage) (map[string]any, error) {
	presets, err := catalog.Presets(parts)
	if err != nil {
		return nil, err
	}
	result := make([]map[string]any, 0, len(presets))
	for _, preset := range presets {
		selections := preset.Selections(parts)
		result = append(result, map[string]any{
			"id": preset.ID, "tier": preset.Tier, "parts": preset.Parts,
			"review": builder.ReviewSelections(selections),
		})
	}
	return map[string]any{"presets": result}, nil
}

type selectionArgs struct {
	Category    builder.Category `json:"category"`
	CatalogID   string           `json:"catalogId"`
	CustomName  string           `json:"customName"`
	Specs       builder.Specs    `json:"specs"`
	PriceTomans *int64           `json:"priceTomans"`
	Quantity    int              `json:"quantity"`
}

// resolve fills catalog specs, so callers only need to send catalog IDs.
func resolve(parts []catalog.Part, inputs []selectionArgs) ([]builder.Selection, error) {
	byID := make(map[string]catalog.Part, len(parts))
	for _, part := range parts {
		byID[part.ID] = part
	}
	selections := make([]builder.Selection, 0, len(inputs))
	for _, input := range inputs {
		selection := builder.Selection{
			Category: input.Category, CatalogID: input.CatalogID, CustomName: strings.TrimSpace(input.CustomName),
			Specs: builder.NormalizeSpecs(input.Specs), PriceTomans: input.PriceTomans, Quantity: input.Quantity,
		}
		if selection.CatalogID != "" {
			part, ok := byID[selection.CatalogID]
			if !ok || part.Category != selection.Category {
				return nil, fmt.Errorf("%q is not a %s part in the catalog", selection.CatalogID, selection.Category)
			}
			selection.Specs = part.Specs
		}
		selections = append(selections, selection)
	}
	if err := builder.ValidateSelections(selections); err != nil {
		return nil, err
	}
	return selections, nil
}

func checkBuild(parts []catalog.Part, raw json.RawMessage) (map[string]any, error) {
	var args struct {
		Selections []selectionArgs `json:"selections"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	selections, err := resolve(parts, args.Selections)
	if err != nil {
		return nil, err
	}
	present := make(map[builder.Category]bool)
	for _, selection := range selections {
		present[selection.Category] = true
	}
	missing := make([]builder.Category, 0)
	for _, category := range builder.Categories {
		if !present[category] {
			missing = append(missing, category)
		}
	}
	return map[string]any{"review": builder.ReviewSelections(selections), "missingCategories": missing}, nil
}

// suggestParts ranks catalog parts in one category by how they fit the
// current selections: parts that cause a mismatch are excluded.
func suggestParts(parts []catalog.Part, raw json.RawMessage) (map[string]any, error) {
	var args struct {
		Category   builder.Category `json:"category"`
		Selections []selectionArgs  `json:"selections"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	if !builder.ValidCategory(args.Category) {
		return nil, fmt.Errorf("unknown category %q", args.Category)
	}
	kept := slices.DeleteFunc(args.Selections, func(input selectionArgs) bool { return input.Category == args.Category })
	base, err := resolve(parts, kept)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]catalog.Part, len(parts))
	for _, part := range parts {
		byID[part.ID] = part
	}
	type suggestion struct {
		Part   catalog.Part    `json:"part"`
		Status string          `json:"status"`
		Checks []builder.Check `json:"checks"`
	}
	result := make([]suggestion, 0)
	for _, rated := range catalog.Suggest(parts, args.Category, base) {
		if rated.Status != builder.StatusMismatch {
			result = append(result, suggestion{Part: byID[rated.PartID], Status: rated.Status, Checks: rated.Checks})
		}
	}
	return map[string]any{"suggestions": result, "count": len(result)}, nil
}

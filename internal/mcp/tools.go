package mcp

var categoryEnum = []string{"case", "motherboard", "cpu", "cooler", "memory", "storage", "graphics", "power"}

var selectionSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"category":   map[string]any{"type": "string", "enum": categoryEnum},
		"catalogId":  map[string]any{"type": "string", "description": "Catalog part ID from search_parts. Omit for a custom part."},
		"customName": map[string]any{"type": "string", "description": "Name of a part that is not in the catalog."},
		"specs": map[string]any{
			"type":        "object",
			"description": "Specifications for a custom part. Ignored for catalog parts.",
			"properties": map[string]any{
				"socket":      map[string]any{"type": "string", "description": "CPU or motherboard socket, e.g. AM5 or LGA1700"},
				"memory":      map[string]any{"type": "string", "description": "DDR4 or DDR5"},
				"formFactor":  map[string]any{"type": "string", "description": "Motherboard size: EATX, ATX, MATX or ITX"},
				"formFactors": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Motherboard sizes a case accepts"},
				"sockets":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Sockets a cooler supports"},
				"powerWatts":  map[string]any{"type": "integer", "description": "CPU peak package power or graphics board power in watts"},
				"wattage":     map[string]any{"type": "integer", "description": "Power supply rated output in watts"},
			},
		},
		"priceTomans": map[string]any{"type": "integer", "minimum": 0, "description": "Optional unit price in whole tomans"},
		"quantity":    map[string]any{"type": "integer", "minimum": 1, "maximum": 4, "description": "Memory only: how many of this memory part (1-4, default 1). The total multiplies the unit price."},
	},
	"required": []string{"category"},
}

const selectionsDescription = "At most one part per category, except storage, which may repeat up to 4 times (the first is the main drive). Only memory takes a quantity."

var readOnly = map[string]any{"readOnlyHint": true, "openWorldHint": false}

var tools = []map[string]any{
	{
		"name":        "list_categories",
		"title":       "List part categories",
		"description": "List PC part categories in physical assembly order and the specification fields each one uses.",
		"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
		"annotations": readOnly,
	},
	{
		"name":        "search_parts",
		"title":       "Search the parts catalog",
		"description": "Search curated PC parts by category, text, socket or memory generation. Each part links to its manufacturer specification.",
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"category": map[string]any{"type": "string", "enum": categoryEnum},
				"query":    map[string]any{"type": "string", "description": "Text to match in manufacturer, model or ID"},
				"socket":   map[string]any{"type": "string", "description": "Only parts for this CPU socket (CPUs, motherboards, coolers)"},
				"memory":   map[string]any{"type": "string", "description": "Only parts for this memory generation"},
				"limit":    map[string]any{"type": "integer", "minimum": 1, "maximum": 50},
			},
		},
		"annotations": readOnly,
	},
	{
		"name":        "get_presets",
		"title":       "Get starter builds",
		"description": "Return curated complete builds (starter, compact, gaming, enthusiast) with their compatibility review and power estimate.",
		"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
		"annotations": readOnly,
	},
	{
		"name":        "check_build",
		"title":       "Check a build",
		"description": "Check a full or partial build: socket, memory, case size, cooler and power supply rules, the price total and which categories are still missing.",
		"inputSchema": map[string]any{
			"type":       "object",
			"properties": map[string]any{"selections": map[string]any{"type": "array", "items": selectionSchema, "description": selectionsDescription}},
			"required":   []string{"selections"},
		},
		"annotations": readOnly,
	},
	{
		"name":        "suggest_parts",
		"title":       "Suggest compatible parts",
		"description": "List catalog parts in one category that do not conflict with the parts already selected.",
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"category":   map[string]any{"type": "string", "enum": categoryEnum},
				"selections": map[string]any{"type": "array", "items": selectionSchema, "description": selectionsDescription},
			},
			"required": []string{"category"},
		},
		"annotations": readOnly,
	},
}

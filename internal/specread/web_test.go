package specread

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"shop-assist/internal/builder"
	"shop-assist/internal/llm"
)

type responderFunc func(context.Context, string, []llm.ResponseTool) (llm.Reply, error)

func (f responderFunc) Respond(ctx context.Context, prompt string, tools []llm.ResponseTool) (llm.Reply, error) {
	return f(ctx, prompt, tools)
}

func TestWebLookupLimitsSearchAndSchema(t *testing.T) {
	web := NewWebLookup(responderFunc(func(_ context.Context, prompt string, tools []llm.ResponseTool) (llm.Reply, error) {
		if !strings.Contains(prompt, "MSI B760M") {
			t.Error("missing product title")
		}
		if len(tools) != 2 || tools[0].Type != "web_search" || !slices.Contains(tools[0].AllowedDomains, "msi.com") ||
			!slices.Contains(tools[0].AllowedDomains, "example.ir") || tools[1].Name != "save_specs" {
			t.Fatalf("unexpected tools %+v", tools)
		}
		var schema struct {
			Properties map[string]json.RawMessage `json:"properties"`
		}
		if err := json.Unmarshal(tools[1].Parameters, &schema); err != nil || len(schema.Properties) != 3 ||
			schema.Properties["socket"] == nil || schema.Properties["memorySlots"] == nil || schema.Properties["sourceUrl"] == nil {
			t.Fatalf("bad schema: %s (%v)", tools[1].Parameters, err)
		}
		if !strings.Contains(string(schema.Properties["socket"]), `"LGA1700"`) {
			t.Error("missing socket enum")
		}
		return llm.Reply{ToolCalls: []llm.ToolCall{{
			Name:      "save_specs",
			Arguments: `{"socket":" lga 1700 ","memory":"DDR4","memorySlots":999,"sourceUrl":"https://us.msi.com/board/spec"}`,
		}}}, nil
	}), []string{"  Example.IR "})
	spec, source, err := web.Lookup(context.Background(), builder.Motherboard, "MSI B760M", []string{"socket", "memorySlots", "wattage", "socket"})
	if err != nil || spec.Socket != "LGA1700" || spec.Memory != "" || spec.MemorySlots != 0 ||
		source != "https://us.msi.com/board/spec" {
		t.Fatalf("specs: %+v, source %q, err %v", spec, source, err)
	}
}

func TestWebLookupRejectsUnsafeSourceAndMalformedValues(t *testing.T) {
	for name, args := range map[string]string{
		"http":          `{"socket":"AM5","sourceUrl":"http://www.amd.com/product"}`,
		"suffix":        `{"socket":"AM5","sourceUrl":"https://www.amd.com.example.org/product"}`,
		"prefix":        `{"socket":"AM5","sourceUrl":"https://evilamd.com/product"}`,
		"credentials":   `{"socket":"AM5","sourceUrl":"https://user@www.amd.com/product"}`,
		"unsafe port":   `{"socket":"AM5","sourceUrl":"https://www.amd.com:23/product"}`,
		"bad socket":    `{"socket":"AM999","sourceUrl":"https://www.amd.com/product"}`,
		"two values":    `{"socket":["AM5","AM4"],"sourceUrl":"https://www.amd.com/product"}`,
		"trailing JSON": `{"socket":"AM5","sourceUrl":"https://www.amd.com/product"}{}`,
	} {
		t.Run(name, func(t *testing.T) {
			web := NewWebLookup(responderFunc(func(context.Context, string, []llm.ResponseTool) (llm.Reply, error) {
				return llm.Reply{ToolCalls: []llm.ToolCall{{Name: "save_specs", Arguments: args}}}, nil
			}), nil)
			specs, source, err := web.Lookup(context.Background(), builder.CPU, "AMD CPU", []string{"socket"})
			if err != nil || specs.Socket != "" || source != "" {
				t.Fatalf("lookup = %+v, %q, %v", specs, source, err)
			}
		})
	}
}

func TestWebLookupKeepsExplicitNoIntegratedGraphics(t *testing.T) {
	web := NewWebLookup(responderFunc(func(context.Context, string, []llm.ResponseTool) (llm.Reply, error) {
		return llm.Reply{ToolCalls: []llm.ToolCall{{
			Name:      "save_specs",
			Arguments: `{"integratedGraphics":false,"sourceUrl":"https://www.intel.com/product"}`,
		}}}, nil
	}), nil)
	specs, source, err := web.Lookup(context.Background(), builder.CPU, "Intel CPU", []string{"integratedGraphics"})
	if err != nil || specs.IntegratedGraphics == nil || *specs.IntegratedGraphics || source == "" {
		t.Fatalf("lookup = %+v, %q, %v", specs, source, err)
	}
}

func TestWebLookupPointsGraphicsPowerAtGPUMaker(t *testing.T) {
	var prompt string
	w := NewWebLookup(responderFunc(func(_ context.Context, in string, _ []llm.ResponseTool) (llm.Reply, error) {
		prompt = in
		return llm.Reply{}, nil
	}), nil)
	if _, _, err := w.Lookup(context.Background(), builder.Graphics, "ASUS Dual RTX 3050", []string{"powerWatts"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(prompt, "nvidia.com") || !strings.Contains(prompt, "Never use the recommended PSU") {
		t.Fatalf("prompt: %s", prompt)
	}
}

func TestWebLookupAllowsConfirmedMakerSites(t *testing.T) {
	w := NewWebLookup(nil, nil)
	for _, source := range []string{
		"https://www.green.ir/products/power-supply",
		"https://faterco.ir/product-category/cpu-cooler",
		"https://www.hiksemitech.com/en/hiksemi/all-products.html",
		"https://www.gamdias.com/en/component/power/KRATOS_E1-500",
		"https://www.xfxforce.com/gpu/rx500",
		"https://www.crucial.com/memory",
	} {
		if !w.allowedSource(source) {
			t.Errorf("%s refused", source)
		}
	}
	for _, source := range []string{"https://greenpower.ir/", "https://xfx.com/", "https://www.digikala.com/product/dkp-1/"} {
		if w.allowedSource(source) {
			t.Errorf("%s allowed", source)
		}
	}
	if len(w.domains) > maxSearchDomains {
		t.Fatalf("%d domains, search allows %d", len(w.domains), maxSearchDomains)
	}
}

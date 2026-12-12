package shop

import (
	"context"
	"sync"
)

// The parts a shop can list the makers of.
const (
	PartMotherboard = "motherboard"
	PartMemory      = "memory"
	PartSSD         = "ssd"
	PartHDD         = "hdd" // internal hard disks
	PartGraphics    = "graphics"
	PartPower       = "power"
	PartCase        = "case"
	PartCooler      = "cooler" // CPU coolers
)

// Brand is a maker as a shop's brand filter names it.
type Brand struct {
	Name   string // usually the English name
	NameFa string // the Persian name, when the shop has one
}

// BrandLister is a Client that can list the makers of a part's category, as
// its own brand filter does. An unknown part lists none.
type BrandLister interface {
	Brands(ctx context.Context, part string) ([]Brand, error)
}

// Brands asks every shop that has a brand filter, at once, each within its
// own timeout. The second result lists the shops that failed (sorted).
func (r *Registry) Brands(ctx context.Context, part string) ([]Brand, []string) {
	codes := r.Codes()
	results := make([][]Brand, len(codes))
	failed := make([]bool, len(codes))
	var wg sync.WaitGroup
	for i, code := range codes {
		lister, ok := r.clients[code].(BrandLister)
		if !ok {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			cctx, cancel := context.WithTimeout(ctx, r.timeout)
			defer cancel()
			var err error
			results[i], err = lister.Brands(cctx, part)
			failed[i] = err != nil
		}()
	}
	wg.Wait()
	var out []Brand
	var bad []string
	for i, code := range codes {
		if failed[i] {
			bad = append(bad, code)
		}
		out = append(out, results[i]...)
	}
	return out, bad
}

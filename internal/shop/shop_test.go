package shop

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestRefStringParseAndJSON(t *testing.T) {
	ref := Ref{Shop: "digikala", ID: "123"}
	if ref.String() != "digikala:123" {
		t.Fatal(ref.String())
	}
	got, err := ParseRef("technolife:43395")
	if err != nil || got != (Ref{"technolife", "43395"}) {
		t.Fatalf("%v %v", got, err)
	}
	for _, bad := range []string{"", "digikala", "digikala:", ":1", "Digikala:1", "a:1", "digikala:1 2"} {
		if _, err := ParseRef(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	raw, _ := json.Marshal(struct{ R Ref }{ref})
	if string(raw) != `{"R":"digikala:123"}` {
		t.Fatal(string(raw))
	}
	var back struct{ R Ref }
	if err := json.Unmarshal(raw, &back); err != nil || back.R != ref {
		t.Fatalf("%v %v", back, err)
	}
	if json.Unmarshal([]byte(`{"R":"nope"}`), &back) == nil {
		t.Fatal("bad ref accepted")
	}
}

type stub struct {
	code  string
	found []Listing
	err   error
	wait  time.Duration
}

func (s stub) Code() string         { return s.code }
func (s stub) ImageHosts() []string { return nil }
func (s stub) Search(ctx context.Context, _ string) ([]Listing, error) {
	if s.wait > 0 {
		select {
		case <-time.After(s.wait):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return s.found, s.err
}
func (s stub) Listing(_ context.Context, id string) (Listing, error) {
	return Listing{Title: s.code + id}, s.err
}
func (s stub) Specs(_ context.Context, id string) (ProductSpecs, error) {
	return ProductSpecs{Title: s.code + id}, s.err
}

func TestRegistrySearchFansOutAndReportsFailures(t *testing.T) {
	a := Listing{Ref: Ref{"aa", "1"}}
	b := Listing{Ref: Ref{"bb", "2"}}
	r, err := NewRegistry(stub{code: "bb", found: []Listing{b}}, stub{code: "aa", found: []Listing{a}},
		stub{code: "cc", err: ErrUnavailable}, stub{code: "dd", wait: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	r.timeout = 20 * time.Millisecond
	found, failed := r.Search(context.Background(), "q")
	if !reflect.DeepEqual(found, []Listing{a, b}) || !reflect.DeepEqual(failed, []string{"cc", "dd"}) {
		t.Fatalf("found %v failed %v", found, failed)
	}
	if l, err := r.Listing(context.Background(), Ref{"bb", "9"}); err != nil || l.Title != "bb9" || l.Ref != (Ref{"bb", "9"}) {
		t.Fatalf("%+v %v", l, err)
	}
	if sp, err := r.Specs(context.Background(), Ref{"aa", "3"}); err != nil || sp.Title != "aa3" {
		t.Fatalf("%+v %v", sp, err)
	}
	if _, err := r.Listing(context.Background(), Ref{"zz", "1"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown shop: %v", err)
	}
	if _, err := NewRegistry(stub{code: "aa"}, stub{code: "aa"}); err == nil {
		t.Fatal("duplicate shop accepted")
	}
}
